package boot

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baowk/dilu-go-kit/registry"
	"github.com/gin-gonic/gin"
)

func releaseConfigFile(t *testing.T, mode, extra string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	data := "server:\n  name: release-config-test\n  addr: '127.0.0.1:0'\n  mode: " + mode + "\njwt:\n  issuer: test\n  audience: [test]\n" + extra
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func releaseConfigEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"DATABASE_DSN", "DATABASE_MAIN_DSN", "REDIS_ADDR", "REDIS_PASSWORD", "REDIS_USERNAME", "JWT_SECRET", "REGISTRY_TOKEN", "REGISTRY_PASSWORD", "NOTIFY_TOKEN", "NOTIFY_WS_URL", "PPROF_TOKEN", "REQUIRE_TLS"} {
		t.Setenv(name, "")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("x", 32))
	t.Setenv("REDIS_PASSWORD", "fake-redis-password")
	t.Setenv("REGISTRY_TOKEN", "fake-registry-token")
	t.Setenv("REGISTRY_PASSWORD", "fake-registry-password")
	t.Setenv("NOTIFY_TOKEN", "fake-notify-token")
	t.Setenv("PPROF_TOKEN", "fake-pprof-token")
}

func TestNewReleaseAcceptsEnvironmentSecrets(t *testing.T) {
	for _, mode := range []string{"release", "production"} {
		t.Run(mode, func(t *testing.T) {
			releaseConfigEnv(t)
			previous := gin.Mode()
			t.Cleanup(func() { gin.SetMode(previous) })
			app, err := New(releaseConfigFile(t, mode, ""))
			if err != nil {
				t.Fatalf("environment credentials rejected: %v", err)
			}
			defer app.Close()
			if app.Config.JWT.Secret != os.Getenv("JWT_SECRET") || app.Config.Redis.Password != os.Getenv("REDIS_PASSWORD") || app.Config.Registry.Token != os.Getenv("REGISTRY_TOKEN") || app.Config.Registry.Password != os.Getenv("REGISTRY_PASSWORD") || app.Config.Notify.Token != os.Getenv("NOTIFY_TOKEN") || app.Config.Diagnostics.Pprof.AuthToken != os.Getenv("PPROF_TOKEN") {
				t.Fatal("environment credentials were not preserved")
			}
			if gin.Mode() != gin.ReleaseMode {
				t.Fatal("Gin did not use release mode")
			}
		})
	}
}

func TestNewReleaseEnvironmentDSNReachesDatabaseInitialization(t *testing.T) {
	for _, variable := range []string{"DATABASE_DSN", "DATABASE_MAIN_DSN"} {
		t.Run(variable, func(t *testing.T) {
			releaseConfigEnv(t)
			previous := gin.Mode()
			t.Cleanup(func() { gin.SetMode(previous) })
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			address := listener.Addr().(*net.TCPAddr)
			listener.Close()
			t.Setenv(variable, fmt.Sprintf("host=127.0.0.1 port=%d user=test dbname=test sslmode=disable connect_timeout=1", address.Port))
			app, err := New(releaseConfigFile(t, "release", "database:\n  main:\n    dsn: ''\n"))
			if app != nil {
				app.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "db[main]:") || strings.Contains(err.Error(), "must use an environment variable") {
				t.Fatalf("expected local database connection failure after release validation, got %v", err)
			}
		})
	}
}

func TestNewReleaseRejectsInlineDSNDespiteEnvironmentOverride(t *testing.T) {
	releaseConfigEnv(t)
	t.Setenv("DATABASE_MAIN_DSN", "postgres://environment")
	_, err := New(releaseConfigFile(t, "release", "database:\n  main:\n    dsn: postgres://inline\n"))
	if err == nil || !strings.Contains(err.Error(), "database.main.dsn must use an environment variable") {
		t.Fatalf("expected source YAML rejection, got %v", err)
	}
}

func TestNewReleaseStillValidatesEnvironmentJWT(t *testing.T) {
	releaseConfigEnv(t)
	t.Setenv("JWT_SECRET", "too-short")
	_, err := New(releaseConfigFile(t, "release", ""))
	if err == nil || !strings.Contains(err.Error(), "jwt.secret must be at least 32 bytes") {
		t.Fatalf("expected final JWT validation, got %v", err)
	}
}

type releaseConfigRegistry struct {
	registry.Registry
	testKVStore
}

func (releaseConfigRegistry) Close() error { return nil }

func TestReleaseInlinePolicyUsesFinalRemoteMode(t *testing.T) {
	for _, inline := range []bool{false, true} {
		t.Run(fmt.Sprint(inline), func(t *testing.T) {
			releaseConfigEnv(t)
			previous := gin.Mode()
			t.Cleanup(func() { gin.SetMode(previous) })
			if err := registry.RegisterBackend("release-config-mode-test", func(registry.Config) (registry.Registry, error) {
				return releaseConfigRegistry{testKVStore: testKVStore{value: []byte("server:\n  mode: release\n")}}, nil
			}); err != nil {
				t.Fatal(err)
			}
			path := releaseConfigFile(t, "debug", "registry:\n  enable: false\n  type: release-config-mode-test\n  endpoints: [fake-registry]\n  configKey: /config/\n")
			if inline {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				data = []byte(strings.Replace(string(data), "jwt:\n", "jwt:\n  secret: fake-inline-secret\n", 1))
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			app, err := New(path)
			if app != nil {
				defer app.Close()
			}
			if inline {
				if err == nil || !strings.Contains(err.Error(), "must use environment variables") {
					t.Fatalf("remote release mode must reject source YAML credentials: %v", err)
				}
			} else if err != nil || app.Config.Server.Mode != "release" {
				t.Fatalf("remote release mode must accept environment credentials: %v", err)
			}
		})
	}
}

func TestNewReleaseRejectsRemoteSecretsDespiteEnvironmentOverride(t *testing.T) {
	for _, payload := range []string{
		"database:\n  main:\n    dsn: postgres://fake\n",
		"jwt:\n  secret: fake\n",
		"redis:\n  password: fake\n",
		"registry:\n  token: fake\n",
	} {
		t.Run(strings.Split(payload, ":")[0], func(t *testing.T) {
			releaseConfigEnv(t)
			if err := registry.RegisterBackend("release-config-secrets-test", func(registry.Config) (registry.Registry, error) {
				return releaseConfigRegistry{testKVStore: testKVStore{value: []byte(payload)}}, nil
			}); err != nil {
				t.Fatal(err)
			}
			path := releaseConfigFile(t, "release", "registry:\n  enable: false\n  type: release-config-secrets-test\n  endpoints: [fake-registry]\n  configKey: /config/\n")
			_, err := New(path)
			if err == nil || !strings.Contains(err.Error(), "not allowed in remote config") {
				t.Fatalf("remote secret was not rejected: %v", err)
			}
		})
	}
}
