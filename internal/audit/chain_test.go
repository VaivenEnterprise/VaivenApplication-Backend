package audit

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

const (
	actorID  = "000000000000000000000001"
	targetID = "000000000000000000000002"
)

func TestChain(t *testing.T) {
	instant := time.Unix(1, 234_567_890).In(time.FixedZone("Mexico", -6*60*60))
	entry, err := NewEntry(actorID, PaymentConfirm, targetID, instant, "req-1", Success)
	if err != nil || entry.At.Location() != time.UTC || entry.At.UnixMilli() != 1234 {
		t.Fatalf("fecha no normalizada: %v; %v", entry.At, err)
	}
	genesis := Genesis()
	first, err := NewLink(1, entry, genesis)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(first.Hash[:]); got != "f7bfd6396b860d220a7d3bb9b29f28a25d441328af3ce59156d311c126af31ac" {
		t.Fatalf("hash = %s", got)
	}
	second, err := NewLink(2, entry, first.Hash)
	if err != nil || second.PrevHash != first.Hash || second.Hash == first.Hash {
		t.Fatalf("segundo enlace inválido: %v", err)
	}
	for _, input := range []struct {
		seq  int64
		prev Digest
	}{{0, genesis}, {1, Digest{}}, {1, first.Hash}, {2, genesis}} {
		if _, err := NewLink(input.seq, entry, input.prev); err == nil {
			t.Errorf("aceptó secuencia o hash previo inválido con seq=%d", input.seq)
		}
	}
}

func TestRejectsUnexpectedFields(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Entry)
	}{
		{"actor correo", func(e *Entry) { e.Actor = "fake@example.invalid" }},
		{"objetivo inválido", func(e *Entry) { e.Target = strings.Repeat("z", 24) }},
		{"acción abierta", func(e *Entry) { e.Action = "anything" }},
		{"resultado abierto", func(e *Entry) { e.Outcome = "unknown" }},
		{"fecha vacía", func(e *Entry) { e.At = time.Time{} }},
		{"petición vacía", func(e *Entry) { e.RequestID = "" }},
		{"petición con separador", func(e *Entry) { e.RequestID = "req\x00one" }},
		{"petición con forma de JWT", func(e *Entry) { e.RequestID = "aaa.bbb.ccc" }},
		{"petición demasiado larga", func(e *Entry) { e.RequestID = strings.Repeat("a", 65) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := Entry{actorID, AccountDelete, targetID, time.Now(), "req-1", Denied}
			tc.mutate(&entry)
			if _, err := NewLink(1, entry, Genesis()); err == nil {
				t.Fatal("aceptó una entrada inválida")
			}
		})
	}
}
