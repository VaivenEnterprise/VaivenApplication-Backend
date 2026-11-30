package audit

import (
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
)

// Digest representa un hash SHA-256 de la cadena de auditoría.
type Digest [sha256.Size]byte

// Genesis devuelve el hash previo que corresponde al primer registro.
func Genesis() Digest {
	return sha256.Sum256([]byte("vaiven-audit-genesis-v1"))
}

// Link contiene una entrada con su posición y sus hashes de encadenamiento.
type Link struct {
	Entry
	Seq      int64
	PrevHash Digest
	Hash     Digest
}

// NewLink valida la entrada y calcula su hash con el formato versionado de la spec.
func NewLink(seq int64, entry Entry, previous Digest) (Link, error) {
	if seq <= 0 || previous == (Digest{}) || (seq == 1) != (previous == Genesis()) {
		return Link{}, errors.New("posición o hash previo de auditoría inválido")
	}
	entry, err := NewEntry(entry.Actor, entry.Action, entry.Target, entry.At, entry.RequestID, entry.Outcome)
	if err != nil {
		return Link{}, err
	}
	// La validación excluye el separador NUL de todos los campos variables.
	payload := strings.Join([]string{
		"v1", strconv.FormatInt(seq, 10), entry.Actor, string(entry.Action),
		entry.Target, strconv.FormatInt(entry.At.UnixMilli(), 10), entry.RequestID,
		string(entry.Outcome), string(previous[:]),
	}, "\x00")
	return Link{Entry: entry, Seq: seq, PrevHash: previous, Hash: sha256.Sum256([]byte(payload))}, nil
}
