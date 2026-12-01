package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
)

type fakeAuditReader struct {
	recs []audit.Record
	err  error
}

func (f fakeAuditReader) Scan(_ context.Context, fn func(audit.Record) (bool, error)) error {
	if f.err != nil {
		return f.err
	}
	for _, r := range f.recs {
		if stop, err := fn(r); err != nil || stop {
			return err
		}
	}
	return nil
}

func auditChain(n int) []audit.Record {
	var out []audit.Record
	prev := audit.Genesis()
	for i := 1; i <= n; i++ {
		e, err := audit.NewEntry("64ab0000000000000000000a", audit.IncidentClose, fmt.Sprintf("64ab00000000000000000%03d", i),
			time.Date(2026, 11, 29, 12, 0, i, 0, time.UTC), "req-1", audit.Success)
		if err != nil {
			panic(err)
		}
		l, err := audit.NewLink(int64(i), e, prev)
		if err != nil {
			panic(err)
		}
		out = append(out, audit.Record{Link: l, ID: "doc" + string(rune('0'+i))})
		prev = l.Hash
	}
	return out
}

func hexOf(d audit.Digest) string { return hex.EncodeToString(d[:]) }

func runAudit(t *testing.T, rd fakeAuditReader, openErr error, args ...string) (int, string, string) {
	t.Helper()
	load := func() (config.Config, error) { return config.Config{MongoURI: "mongodb://u:secreto@h/db"}, nil }
	open := func(context.Context, config.Config) (audit.Reader, func(), error) {
		if openErr != nil {
			return nil, nil, openErr
		}
		return rd, func() {}, nil
	}
	var out, errb bytes.Buffer
	code := runAuditVerify(args, &out, &errb, load, open)
	return code, out.String(), errb.String()
}

func TestAuditVerifyIntactChain(t *testing.T) {
	recs := auditChain(4)
	code, out, _ := runAudit(t, fakeAuditReader{recs: recs}, nil)
	if code != auditVerifyOK || !strings.Contains(out, "registros: 4") || !strings.Contains(out, hexOf(recs[3].Hash)) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestAuditVerifyEmptyChainIsIntact(t *testing.T) {
	code, out, _ := runAudit(t, fakeAuditReader{}, nil)
	if code != auditVerifyOK || !strings.Contains(out, "registros: 0") || !strings.Contains(out, hexOf(audit.Genesis())) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestAuditVerifyExportHead(t *testing.T) {
	recs := auditChain(3)
	code, out, _ := runAudit(t, fakeAuditReader{recs: recs}, nil, "--export-head")
	if code != auditVerifyOK || out != "3 "+hexOf(recs[2].Hash)+"\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestAuditVerifyDetectsManipulation(t *testing.T) {
	cases := []struct {
		name string
		mut  func([]audit.Record) []audit.Record
		want string
	}{
		{"modificado", func(r []audit.Record) []audit.Record { r[1].Target = "64ab0000000000000000ffff"; return r }, "seq=2 id=\"doc2\": hash_no_coincide"},
		{"eliminado del medio", func(r []audit.Record) []audit.Record { return append(r[:1], r[2:]...) }, "seq=3 id=\"doc3\": hueco_de_secuencia"},
		{"insertado a mano", func(r []audit.Record) []audit.Record {
			r[1] = audit.Record{Link: audit.Link{Entry: r[1].Entry, Seq: 2, PrevHash: audit.Genesis(), Hash: r[1].Hash}, ID: "mano"}
			return r
		}, "seq=2 id=\"mano\": prevhash_no_coincide"},
		{"documento mal formado", func(r []audit.Record) []audit.Record { r[2].Malformed = true; return r }, "seq=3 id=\"doc3\": registro_invalido"},
	}
	for _, c := range cases {
		code, out, errOut := runAudit(t, fakeAuditReader{recs: c.mut(auditChain(4))}, nil)
		if code != auditVerifyTampered || !strings.Contains(errOut, c.want) || out != "" {
			t.Errorf("%s: code=%d err=%q out=%q", c.name, code, errOut, out)
		}
		// Solo posición e identificador: nunca valores del registro.
		for _, leak := range []string{"64ab0000000000000000000a", "req-1", "ffff"} {
			if strings.Contains(errOut, leak) {
				t.Errorf("%s: la salida filtra %q", c.name, leak)
			}
		}
	}
}

func TestAuditVerifyAnchorDetectsTailDeletion(t *testing.T) {
	recs := auditChain(5)
	anchor := hexOf(recs[4].Hash)
	if code, out, _ := runAudit(t, fakeAuditReader{recs: recs}, nil, "--head", anchor); code != auditVerifyOK || !strings.Contains(out, "ancla: encontrada") {
		t.Fatalf("intacta: code=%d out=%q", code, out)
	}
	code, _, errOut := runAudit(t, fakeAuditReader{recs: recs[:3]}, nil, "--head", strings.ToUpper(anchor))
	if code != auditVerifyTampered || !strings.Contains(errOut, "no aparece") {
		t.Fatalf("cola borrada: code=%d err=%q", code, errOut)
	}
	if code, _, _ := runAudit(t, fakeAuditReader{}, nil, "--head", anchor); code != auditVerifyTampered {
		t.Errorf("cadena vacía con ancla debe fallar: %d", code)
	}
}

func TestAuditVerifyErrors(t *testing.T) {
	if code, _, _ := runAudit(t, fakeAuditReader{}, errors.New("sin conexión a mongodb://u:secreto@h/db")); code != auditVerifyFailure {
		t.Errorf("abrir: %d", code)
	}
	code, _, errOut := runAudit(t, fakeAuditReader{err: errors.New("lectura mongodb://u:secreto@h/db")}, nil)
	if code != auditVerifyFailure || strings.Contains(errOut, "secreto") {
		t.Errorf("lectura: code=%d err=%q", code, errOut)
	}
	for _, args := range [][]string{{"extra"}, {"--desconocida"}, {"--head", "xyz"}, {"--head", strings.Repeat("g", 64)}} {
		if code, _, _ := runAudit(t, fakeAuditReader{}, nil, args...); code != auditVerifyFailure {
			t.Errorf("args %v: %d", args, code)
		}
	}
	var out, errb bytes.Buffer
	bad := func() (config.Config, error) { return config.Config{}, errors.New("config") }
	if code := runAuditVerify(nil, &out, &errb, bad, nil); code != auditVerifyFailure {
		t.Errorf("config: %d", code)
	}
}

func TestRunDispatchesAuditVerify(t *testing.T) {
	var out, errb bytes.Buffer
	load := func() (config.Config, error) { return config.Config{}, nil }
	extra := extraDeps{audit: func(context.Context, config.Config) (audit.Reader, func(), error) {
		return fakeAuditReader{recs: auditChain(2)}, func() {}, nil
	}}
	code := run([]string{"audit-verify", "--export-head"}, &out, &errb, load, nil, nil, nil, nil, extra)
	if code != 0 || !strings.HasPrefix(out.String(), "2 ") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
	}
}
