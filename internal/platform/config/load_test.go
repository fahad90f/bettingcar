package config

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// isolate gives the test an empty working directory and clears every variable the
// loader reads, so the developer's own environment cannot leak into the test.
func isolate(t *testing.T) {
	t.Helper()
	names := slices.Concat(
		slices.Collect(maps.Keys(localVars())),
		slices.Collect(maps.Keys(productionVars())),
		[]string{"APP_ENV", "HTTP_ADDR", "TRUSTED_PROXY_CIDRS", "STORAGE_FS_ROOT", "S3_USE_TLS", "SMTP_PORT",
			"SMTP_STARTTLS", "PAYMENTS_LIVE_ENABLED", "WEBAUTHN_RP_ID", "WEBAUTHN_RP_NAME", "WEBAUTHN_RP_ORIGINS",
			"RUN_WORKERS_IN_API", "LOG_LEVEL"},
	)
	for _, name := range names {
		t.Setenv(name, "")
	}
	t.Chdir(t.TempDir())
}

func writeDotenv(t *testing.T, vars map[string]string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("# written by the test\n")
	for name, value := range vars {
		b.WriteString(name + "=" + value + "\n")
	}
	if err := os.WriteFile(dotenvPath, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadReadsTheDotenvFileForLocalUse(t *testing.T) {
	isolate(t)
	writeDotenv(t, localVars())

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("a complete local .env should be a valid configuration: %v", err)
	}
	if c.Env != EnvLocal || !c.DemoEnabled() || c.StorageDriver != StorageFS {
		t.Errorf("env=%s demo=%v storage=%q", c.Env, c.DemoEnabled(), c.StorageDriver)
	}
}

func TestProcessEnvironmentWinsOverTheDotenvFile(t *testing.T) {
	isolate(t)
	writeDotenv(t, localVars())
	t.Setenv("HTTP_ADDR", "127.0.0.1:9999")
	t.Setenv("MAIL_DRIVER", "none")
	t.Setenv("APP_ENV", "local")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != "127.0.0.1:9999" || c.MailDriver != MailNone {
		t.Errorf("addr=%q mail=%q, want the process values", c.HTTPAddr, c.MailDriver)
	}
	if c.PaymentsProvider != PaymentsSandbox {
		t.Errorf("payments=%q, want the value from .env for a variable the process does not set", c.PaymentsProvider)
	}
}

func TestDotenvFileIsIgnoredOutsideLocal(t *testing.T) {
	for _, env := range []string{"test", "staging", "production"} {
		t.Run(env, func(t *testing.T) {
			isolate(t)
			writeDotenv(t, localVars())
			t.Setenv("APP_ENV", env)

			c, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if c.DatabaseURL != "" || c.DemoMode || c.StorageDriver != "" {
				t.Errorf("values from .env were used with APP_ENV=%s", env)
			}
		})
	}
}

func TestDotenvFileCannotSelectADeployedEnvironment(t *testing.T) {
	tests := []struct {
		env     string
		problem string
	}{
		{"test", ""},
		{"local", ""},
		{"production", `APP_ENV is "production" in the .env file; a .env file may only select local or test, set it in the process environment instead`},
		{"staging", `APP_ENV is "staging" in the .env file; a .env file may only select local or test, set it in the process environment instead`},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			isolate(t)
			writeDotenv(t, with(localVars(), map[string]string{"APP_ENV": tt.env}))

			c, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			got := problemsOf(t, c.Validate())
			if tt.problem == "" && len(got) != 0 {
				t.Errorf("unexpected problems: %v", got)
			}
			if tt.problem != "" && !slices.Contains(got, tt.problem) {
				t.Errorf("missing problem %q in %v", tt.problem, got)
			}
		})
	}
}

func TestLoadWithoutADotenvFile(t *testing.T) {
	isolate(t)
	for name, value := range localVars() {
		t.Setenv(name, value)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Errorf("configuration from the process environment alone: %v", err)
	}
}

func TestEmptyVariablesCountAsUnset(t *testing.T) {
	isolate(t)
	writeDotenv(t, with(localVars(), map[string]string{"HTTP_ADDR": "", "COOKIE_SECURE": "", "TRUSTED_PROXY_CIDRS": ""}))
	t.Setenv("SCANNER", "   ")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":8080" || !c.CookieSecure || len(c.TrustedProxies) != 2 {
		t.Errorf("addr=%q secure=%v proxies=%v, want the defaults", c.HTTPAddr, c.CookieSecure, c.TrustedProxies)
	}
	if c.Scanner != ScannerSignatureStub {
		t.Errorf("scanner=%q, want the .env value when the process variable is blank", c.Scanner)
	}
}

func TestLoadFailsOnAMalformedDotenvFile(t *testing.T) {
	isolate(t)
	if err := os.WriteFile(dotenvPath, []byte("APP_ENV=local\nthis line is wrong\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	if want := "config: .env: line 2: expected NAME=value"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}
