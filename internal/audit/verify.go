package audit

import (
	"context"
	"encoding/hex"
)

// Record es un enlace leído de la base: el Link más el identificador del
// documento (para informar dónde se rompió la cadena) y una marca para los
// documentos que no se pudieron leer con la forma esperada.
type Record struct {
	Link
	// ID es el _id del documento; no entra en el hash.
	ID string
	// Malformed marca un documento ilegible (tipos cambiados, hash no
	// hexadecimal, insertado a mano): el verificador lo informa.
	Malformed bool
}

// BreakKind clasifica el primer punto de ruptura de la cadena.
type BreakKind string

// Tipos de ruptura que detecta el verificador (spec 020, RF-06).
const (
	// BreakGap: faltan registros (borrado del medio, o el primero no es el 1) o
	// hay registros reordenados.
	BreakGap BreakKind = "hueco_de_secuencia"
	// BreakOrder: una posición repetida (registro duplicado).
	BreakOrder BreakKind = "secuencia_repetida"
	// BreakPrevHash: el registro no apunta al anterior (cadena cortada o registro insertado).
	BreakPrevHash BreakKind = "prevhash_no_coincide"
	// BreakHash: los campos no producen el hash guardado (registro modificado).
	BreakHash BreakKind = "hash_no_coincide"
	// BreakInvalid: el documento no tiene la forma de un registro válido.
	BreakInvalid BreakKind = "registro_invalido"
)

// Break es el primer punto de ruptura: solo posición, identificador y tipo
// (nunca los valores del registro).
type Break struct {
	Kind BreakKind
	Seq  int64
	ID   string
}

// Verifier recorre la cadena en orden ascendente de seq y detecta la primera
// ruptura. Es puro: no lee de ninguna base. Recalcula cada hash con NewLink, la
// misma función que usa el escritor, así que no hay dos formatos que mantener.
type Verifier struct {
	anchor      Digest
	hasAnchor   bool
	nextSeq     int64
	prev        Digest
	count       int64
	head        Digest
	anchorFound bool
	broken      *Break
}

// NewVerifier crea un verificador. anchor es el hash de cabeza anclado fuera de
// la base (RF-08) en hexadecimal, o vacío si no hay; un valor que no sea un
// hash SHA-256 en hexadecimal devuelve ok=false.
func NewVerifier(anchor string) (v *Verifier, ok bool) {
	v = &Verifier{nextSeq: 1, prev: Genesis()}
	if anchor == "" {
		return v, true
	}
	b, err := hex.DecodeString(anchor)
	if err != nil || len(b) != len(v.anchor) {
		return nil, false
	}
	copy(v.anchor[:], b)
	v.hasAnchor = true
	return v, true
}

// Add examina r, que debe llegar en orden ascendente de seq. Devuelve la
// ruptura si la hay (y ya no examina más registros); si no, nil.
func (v *Verifier) Add(r Record) *Break {
	if v.broken != nil {
		return v.broken
	}
	fail := func(k BreakKind) *Break {
		v.broken = &Break{Kind: k, Seq: r.Seq, ID: r.ID}
		return v.broken
	}
	switch {
	case r.Malformed:
		return fail(BreakInvalid)
	case r.Seq > v.nextSeq:
		return fail(BreakGap)
	case r.Seq < v.nextSeq:
		return fail(BreakOrder)
	}
	if r.PrevHash != v.prev {
		return fail(BreakPrevHash)
	}
	// NewLink valida los campos (sin PII ni formas inesperadas) y calcula el hash.
	want, err := NewLink(r.Seq, r.Entry, r.PrevHash)
	if err != nil {
		return fail(BreakInvalid)
	}
	if want.Hash != r.Hash {
		return fail(BreakHash)
	}
	v.prev, v.head = r.Hash, r.Hash
	v.nextSeq++
	v.count++
	if v.hasAnchor && r.Hash == v.anchor {
		v.anchorFound = true
	}
	return nil
}

// Result es el resumen de una verificación sin ruptura.
type Result struct {
	// Count es el número de registros verificados.
	Count int64
	// Head es el hash de la cabeza en hexadecimal (el génesis si la cadena está vacía).
	Head string
	// AnchorChecked indica que se pidió comparar con un hash anclado.
	AnchorChecked bool
	// AnchorFound indica que el hash anclado aparece en la cadena (la cola no
	// fue borrada ni reescrita desde que se ancló).
	AnchorFound bool
}

// Result devuelve el resumen. Con ancla, la cadena solo es íntegra si contiene
// el hash anclado: si no aparece, se borró la cola o se reescribió la cadena.
func (v *Verifier) Result() Result {
	head := v.head
	if v.count == 0 {
		head = Genesis()
	}
	return Result{Count: v.count, Head: hex.EncodeToString(head[:]), AnchorChecked: v.hasAnchor, AnchorFound: v.anchorFound}
}

// Broken devuelve la ruptura encontrada, o nil.
func (v *Verifier) Broken() *Break { return v.broken }

// Reader recorre la cadena para verificarla (solo lectura).
type Reader interface {
	// Scan llama a fn con cada registro en orden ascendente de Seq y se detiene
	// si fn devuelve un error o stop es true.
	Scan(ctx context.Context, fn func(Record) (stop bool, err error)) error
}
