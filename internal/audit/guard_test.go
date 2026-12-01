package audit

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

const (
	adminA = "64ab0000000000000000000a"
	userB  = "64ab0000000000000000000b"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// memRecorder es un Recorder en memoria que deshace con fakeTx.
type memRecorder struct {
	entries []Entry
	err     error
}

func (m *memRecorder) Record(_ context.Context, e Entry) error {
	if m.err != nil {
		return m.err
	}
	if err := e.Validate(); err != nil {
		return err
	}
	m.entries = append(m.entries, e)
	return nil
}

// fakeTx imita TxRunner: si fn falla, deshace lo que Record escribió.
type fakeTx struct{ rec *memRecorder }

func (f fakeTx) Do(ctx context.Context, fn func(context.Context) error) error {
	n := len(f.rec.entries)
	if err := fn(ctx); err != nil {
		f.rec.entries = f.rec.entries[:n]
		return err
	}
	return nil
}

func newGuard(rec *memRecorder, failures *[]Action) Guard {
	return Guard{
		Rec: rec, Tx: fakeTx{rec}, Now: func() time.Time { return t0 },
		RequestID: func(context.Context) string { return "req-1" },
		OnFailure: func(_ context.Context, a Action) { *failures = append(*failures, a) },
	}
}

func isUnavailable(err error) bool {
	var de *shared.Error
	return errors.As(err, &de) && de.Code == shared.CodeUnavailable
}

func TestGuardDoRecordsWithAction(t *testing.T) {
	rec, failures := &memRecorder{}, []Action{}
	g := newGuard(rec, &failures)
	done := false
	err := g.Do(context.Background(), adminA, SanctionApply, func(context.Context) (string, error) {
		done = true
		return userB, nil
	})
	if err != nil || !done || len(rec.entries) != 1 {
		t.Fatalf("err=%v recs=%+v", err, rec.entries)
	}
	e := rec.entries[0]
	if e.Actor != adminA || e.Action != SanctionApply || e.Target != userB || e.Outcome != Success || e.RequestID != "req-1" || !e.At.Equal(t0) {
		t.Errorf("entrada = %+v", e)
	}
	if len(failures) != 0 {
		t.Error("sin fallo no se avisa")
	}
}

func TestGuardDefaultsRequestIDAndClock(t *testing.T) {
	rec := &memRecorder{}
	g := Guard{Rec: rec}
	if err := g.Record(context.Background(), adminA, AdminAccessData, userB, Success); err != nil {
		t.Fatal(err)
	}
	if rec.entries[0].RequestID != NoRequestID || rec.entries[0].At.IsZero() {
		t.Errorf("entrada = %+v", rec.entries[0])
	}
}

func TestGuardDoActionErrorLeavesNoEntry(t *testing.T) {
	rec, failures := &memRecorder{}, []Action{}
	conflict := shared.NewConflict("ya cerrada")
	err := newGuard(rec, &failures).Do(context.Background(), adminA, IncidentClose, func(context.Context) (string, error) {
		return "", conflict
	})
	if err != conflict || len(rec.entries) != 0 {
		t.Fatalf("err=%v entradas=%d", err, len(rec.entries))
	}
}

func TestGuardDoFailsClosedWith503(t *testing.T) {
	rec, failures := &memRecorder{err: errors.New("mongo caído")}, []Action{}
	err := newGuard(rec, &failures).Do(context.Background(), adminA, AdminResolveReport, func(context.Context) (string, error) {
		return userB, nil
	})
	if !isUnavailable(err) || !errors.Is(err, ErrWrite) {
		t.Fatalf("debe ser 503: %v", err)
	}
	if len(failures) != 1 || failures[0] != AdminResolveReport {
		t.Errorf("OnFailure = %v", failures)
	}
}

func TestGuardInvalidEntryFailsClosed(t *testing.T) {
	rec, failures := &memRecorder{}, []Action{}
	err := newGuard(rec, &failures).Do(context.Background(), "ana@example.com", SanctionApply, func(context.Context) (string, error) {
		return userB, nil
	})
	if !isUnavailable(err) || len(rec.entries) != 0 {
		t.Fatalf("un actor con forma de correo no se registra y la acción falla: %v", err)
	}
}

func TestGuardDisabledJustRuns(t *testing.T) {
	var g Guard
	ran := false
	if err := g.Do(context.Background(), "", SanctionApply, func(context.Context) (string, error) { ran = true; return "", nil }); err != nil || !ran {
		t.Fatalf("err=%v ran=%v", err, ran)
	}
	if g.Enabled() || g.Record(context.Background(), "", SanctionApply, "", Success) != nil || g.InTx(context.Background(), "", SanctionApply, "", Success) != nil {
		t.Error("apagado no audita")
	}
	g.BestEffort(context.Background(), "", SanctionApply, "", Success)
}

func TestGuardWithoutTxStillRecords(t *testing.T) {
	rec := &memRecorder{}
	g := Guard{Rec: rec}
	if err := g.Do(context.Background(), adminA, AdminAddIncidentNote, func(context.Context) (string, error) { return userB, nil }); err != nil || len(rec.entries) != 1 {
		t.Fatalf("err=%v entradas=%d", err, len(rec.entries))
	}
}

func TestGuardRecordInTxAndBestEffort(t *testing.T) {
	rec, failures := &memRecorder{err: errors.New("x")}, []Action{}
	g := newGuard(rec, &failures)
	g.BestEffort(context.Background(), userB, RefreshReuse, userB, Denied)
	if len(failures) != 1 {
		t.Fatalf("BestEffort debe avisar sin propagar: %v", failures)
	}
	if err := g.Record(context.Background(), userB, AdminLogin, userB, Success); !isUnavailable(err) {
		t.Fatalf("Record debe ser 503: %v", err)
	}
	err := g.InTx(context.Background(), userB, AccountDelete, userB, Success)
	if !errors.Is(err, ErrWrite) || isUnavailable(err) {
		t.Fatalf("InTx conserva ErrWrite sin traducir: %v", err)
	}
	if got := g.Closed(context.Background(), AccountDelete, errors.New("otro")); got == nil || isUnavailable(got) {
		t.Errorf("Closed no debe traducir errores ajenos: %v", got)
	}
	if g.Closed(context.Background(), AccountDelete, nil) != nil {
		t.Error("nil sigue siendo nil")
	}
}

// chain arma n enlaces válidos (a partir del génesis).
func chain(t *testing.T, n int) []Record {
	t.Helper()
	var out []Record
	prev := Genesis()
	for i := 1; i <= n; i++ {
		e, err := NewEntry(adminA, IncidentClose, fmt.Sprintf("64ab00000000000000000%03d", i), t0.Add(time.Duration(i)*time.Second), "req-1", Success)
		if err != nil {
			t.Fatal(err)
		}
		l, err := NewLink(int64(i), e, prev)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, Record{Link: l, ID: fmt.Sprintf("doc%d", i)})
		prev = l.Hash
	}
	return out
}

// reseal recalcula el hash del propio registro (un atacante que recalcula solo ese).
func reseal(t *testing.T, r Record) Record {
	t.Helper()
	l, err := NewLink(r.Seq, r.Entry, r.PrevHash)
	if err != nil {
		t.Fatal(err)
	}
	r.Link = l
	return r
}

func verify(t *testing.T, anchor string, recs []Record) (*Break, Result) {
	t.Helper()
	v, ok := NewVerifier(anchor)
	if !ok {
		t.Fatal("ancla inválida")
	}
	for _, r := range recs {
		if b := v.Add(r); b != nil {
			return b, v.Result()
		}
	}
	return nil, v.Result()
}

func TestVerifierIntactChain(t *testing.T) {
	recs := chain(t, 6)
	b, res := verify(t, "", recs)
	if b != nil || res.Count != 6 || res.Head != hex.EncodeToString(recs[5].Hash[:]) || res.AnchorChecked {
		t.Fatalf("break=%v res=%+v", b, res)
	}
	if b, res := verify(t, "", nil); b != nil || res.Count != 0 || res.Head != hex.EncodeToString(func() []byte { g := Genesis(); return g[:] }()) {
		t.Fatalf("cadena vacía: %v %+v", b, res)
	}
}

func TestVerifierDetectsEveryTampering(t *testing.T) {
	other, _ := NewEntry(userB, PaymentConfirm, userB, t0, "req-9", Denied)
	cases := []struct {
		name string
		mut  func([]Record) []Record
		kind BreakKind
		seq  int64
	}{
		{"campo modificado", func(r []Record) []Record { r[2].Target = userB; return r }, BreakHash, 3},
		{"resultado modificado", func(r []Record) []Record { r[3].Outcome = Denied; return r }, BreakHash, 4},
		{"hash modificado", func(r []Record) []Record { r[1].Hash[0] ^= 0xff; return r }, BreakHash, 2},
		{"un registro recalculado, el siguiente ya no apunta", func(r []Record) []Record {
			r[1].Actor = userB
			r[1] = reseal(t, r[1])
			return r
		}, BreakPrevHash, 3},
		{"registro del medio eliminado", func(r []Record) []Record { return append(r[:2], r[3:]...) }, BreakGap, 4},
		{"primer registro eliminado", func(r []Record) []Record { return r[1:] }, BreakGap, 2},
		{"registro duplicado", func(r []Record) []Record { return append(r[:3], append([]Record{r[2]}, r[3:]...)...) }, BreakOrder, 3},
		{"registros reordenados", func(r []Record) []Record { r[1], r[2] = r[2], r[1]; return r }, BreakGap, 3},
		{"insertado a mano al final con hash falso", func(r []Record) []Record {
			l := Link{Entry: other, Seq: 7, PrevHash: r[5].Hash}
			l.Hash[0] = 1
			return append(r, Record{Link: l, ID: "mano"})
		}, BreakHash, 7},
		{"insertado a mano apuntando al génesis", func(r []Record) []Record {
			r[2] = Record{Link: Link{Entry: other, Seq: 3, PrevHash: Genesis(), Hash: r[2].Hash}, ID: "mano"}
			return r
		}, BreakPrevHash, 3},
		{"cadena cortada", func(r []Record) []Record {
			r[4].PrevHash = Genesis() // NewLink no lo calcularía: se escribió a mano
			return r
		}, BreakPrevHash, 5},
		{"documento mal formado", func(r []Record) []Record { r[2].Malformed = true; return r }, BreakInvalid, 3},
		{"campo con forma de correo insertado a mano", func(r []Record) []Record { r[2].Actor = "ana@example.com"; return r }, BreakInvalid, 3},
	}
	for _, c := range cases {
		b, _ := verify(t, "", c.mut(chain(t, 6)))
		if b == nil {
			t.Errorf("%s: no se detectó", c.name)
			continue
		}
		if b.Kind != c.kind || b.Seq != c.seq {
			t.Errorf("%s: break = %+v, want %s en %d", c.name, b, c.kind, c.seq)
		}
	}
}

func TestVerifierStopsAtFirstBreak(t *testing.T) {
	recs := chain(t, 5)
	recs[1].Target = userB
	v, _ := NewVerifier("")
	var first *Break
	for _, r := range recs {
		if b := v.Add(r); b != nil && first == nil {
			first = b
		}
	}
	if first == nil || first.Seq != 2 || v.Broken() != first || v.Add(recs[4]) != first {
		t.Fatalf("primera ruptura = %+v", first)
	}
}

func TestAnchorDetectsTailDeletion(t *testing.T) {
	recs := chain(t, 6)
	anchor := hex.EncodeToString(recs[5].Hash[:])
	if b, res := verify(t, anchor, recs); b != nil || !res.AnchorChecked || !res.AnchorFound {
		t.Fatalf("intacta con ancla: %v %+v", b, res)
	}
	if _, res := verify(t, anchor, chain(t, 8)); !res.AnchorFound {
		t.Error("el ancla debe seguir en una cadena más larga")
	}
	b, res := verify(t, anchor, recs[:4])
	if b != nil || !res.AnchorChecked || res.AnchorFound {
		t.Fatalf("cola borrada: %v %+v", b, res)
	}
	if b, res := verify(t, strings.ToUpper(anchor), recs); b != nil || !res.AnchorFound {
		t.Errorf("el ancla en mayúsculas también es válida: %v %+v", b, res)
	}
	for _, bad := range []string{"xyz", strings.Repeat("g", 64), anchor[:60]} {
		if _, ok := NewVerifier(bad); ok {
			t.Errorf("ancla %q debe rechazarse", bad)
		}
	}
}

func TestNewActionsAreInTheCatalog(t *testing.T) {
	for _, a := range []Action{AdminLogin, RefreshReuse} {
		e, err := NewEntry(adminA, a, userB, t0, "req-1", Success)
		if err != nil || e.Action != a {
			t.Errorf("%s: %v", a, err)
		}
	}
}
