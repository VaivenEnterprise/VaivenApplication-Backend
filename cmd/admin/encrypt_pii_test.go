package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	authmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
)

type fakePII struct {
	rep     authmongo.PhoneReport
	err     error
	applied []bool
}

func (f *fakePII) ReencryptPhones(_ context.Context, apply bool) (authmongo.PhoneReport, error) {
	f.applied = append(f.applied, apply)
	return f.rep, f.err
}

func TestRunEncryptPII(t *testing.T) {
	dev := func() (config.Config, error) { return config.Config{AppEnv: config.EnvDevelopment}, nil }
	prod := func() (config.Config, error) { return config.Config{AppEnv: config.EnvProduction}, nil }
	badLoad := func() (config.Config, error) { return config.Config{}, errors.New("config") }
	cases := []struct {
		name    string
		args    []string
		load    func() (config.Config, error)
		fake    *fakePII
		want    int
		applied []bool
		out     string
	}{
		{"dry-run por omisión", nil, dev, &fakePII{rep: authmongo.PhoneReport{Scanned: 3, Plain: 2, Current: 1}}, 0, []bool{false}, "cifraría=2"},
		{"apply con respaldo", []string{"--apply", "--backup-ref", "r1"}, dev, &fakePII{rep: authmongo.PhoneReport{Scanned: 3, Plain: 2, Current: 1, Updated: 2}}, 0, []bool{true}, "cifró=2"},
		{"apply sin respaldo", []string{"--apply"}, dev, &fakePII{}, 2, nil, ""},
		{"apply en producción sin confirmar", []string{"--apply", "--backup-ref", "r1"}, prod, &fakePII{}, 2, nil, ""},
		{"apply en producción confirmado", []string{"--apply", "--backup-ref", "r1", "--yes-production"}, prod, &fakePII{}, 0, []bool{true}, ""},
		{"ilegibles", nil, dev, &fakePII{rep: authmongo.PhoneReport{Scanned: 1, Unreadable: 1}}, 1, []bool{false}, "ilegibles=1"},
		{"error del re-cifrador", nil, dev, &fakePII{err: errors.New("boom")}, 2, []bool{false}, ""},
		{"opción desconocida", []string{"--x"}, dev, &fakePII{}, 2, nil, ""},
		{"configuración inválida", nil, badLoad, &fakePII{}, 2, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			factory := func(context.Context, config.Config) (phoneReencryptor, func(), error) { return c.fake, func() {}, nil }
			var out, errb bytes.Buffer
			code := runEncryptPII(c.args, &out, &errb, c.load, factory)
			if code != c.want {
				t.Fatalf("código = %d, quería %d\n%s%s", code, c.want, out.String(), errb.String())
			}
			if len(c.fake.applied) != len(c.applied) || (len(c.applied) > 0 && c.fake.applied[0] != c.applied[0]) {
				t.Errorf("apply = %v, quería %v", c.fake.applied, c.applied)
			}
			if !strings.Contains(out.String(), c.out) {
				t.Errorf("salida sin %q:\n%s", c.out, out.String())
			}
		})
	}
}

func TestEncryptPIIFactoryErrorAndViaRun(t *testing.T) {
	fail := func(context.Context, config.Config) (phoneReencryptor, func(), error) {
		return nil, nil, errors.New("sin llave")
	}
	if code := runEncryptPII(nil, &bytes.Buffer{}, &bytes.Buffer{}, loadOK, fail); code != encryptPIIFailure {
		t.Errorf("fábrica con error: código = %d", code)
	}
	ok := func(context.Context, config.Config) (phoneReencryptor, func(), error) {
		return &fakePII{}, func() {}, nil
	}
	if code := run([]string{"encrypt-pii"}, &bytes.Buffer{}, &bytes.Buffer{}, loadOK, nil, nil, nil, nil, extraDeps{pii: ok}); code != 0 {
		t.Errorf("vía run: código = %d", code)
	}
}

func TestMongoPIIRequiresKey(t *testing.T) {
	if _, _, err := mongoPII(context.Background(), config.Config{}); err == nil || !strings.Contains(err.Error(), "PII_ENCRYPTION_KEY") {
		t.Errorf("sin llave: %v", err)
	}
}
