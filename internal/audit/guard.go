package audit

import (
	"context"
	"errors"
	"fmt"
	"time"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
)

// NoRequestID es el requestId de las acciones fuera de una petición HTTP.
const NoRequestID = "none"

// ErrWrite envuelve cualquier fallo al escribir la entrada de auditoría: la
// operación auditada debe fallar (fallo cerrado, spec 020 RF-05).
var ErrWrite = errors.New("audit: no se pudo escribir el registro de auditoría")

// Tx ejecuta fn en una transacción de la base (lo implementa
// adapter/mongo.TxRunner). fn puede ejecutarse más de una vez, así que no debe
// dejar estado fuera de la base (avisos, correos) hasta que Do devuelva nil.
type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type noTx struct{}

func (noTx) Do(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

// Guard es lo que reciben los casos de uso: une el puerto Recorder con la
// transacción. El valor cero está apagado (Rec nil): las operaciones se ejecutan
// sin auditar, y es lo que usan las pruebas de cada módulo; cmd/api siempre lo
// arma con la bitácora real.
type Guard struct {
	Rec Recorder
	Tx  Tx
	// Now da la hora de la entrada; nil = time.Now.
	Now func() time.Time
	// RequestID lee el requestId del contexto; nil o vacío = NoRequestID.
	RequestID func(context.Context) string
	// OnFailure se llama cuando no se pudo escribir la entrada de una acción
	// (evento de seguridad, RF-05). Opcional.
	OnFailure func(ctx context.Context, a Action)
}

// Enabled indica si la auditoría está activa.
func (g Guard) Enabled() bool { return g.Rec != nil }

var errUnavailable = shared.NewUnavailable("No pudimos completar la operación en este momento. Intenta de nuevo en unos minutos.")

func (g Guard) entry(ctx context.Context, actor string, action Action, target string, outcome Outcome) Entry {
	now := time.Now
	if g.Now != nil {
		now = g.Now
	}
	rid := ""
	if g.RequestID != nil {
		rid = g.RequestID(ctx)
	}
	if rid == "" {
		rid = NoRequestID
	}
	return Entry{Actor: actor, Action: action, Target: target, At: now().UTC().Truncate(time.Millisecond), RequestID: rid, Outcome: outcome}
}

// record escribe la entrada y envuelve cualquier fallo en ErrWrite.
func (g Guard) record(ctx context.Context, e Entry) error {
	if err := g.Rec.Record(ctx, e); err != nil {
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}
	return nil
}

// Do ejecuta la acción y su entrada en UNA transacción (RF-05, fallo cerrado):
//
//   - fn hace los cambios con el ctx de la transacción y devuelve el id del
//     objetivo (24 caracteres hexadecimales);
//   - si fn falla, nada se escribe y no hay entrada;
//   - si la entrada no se puede escribir, la transacción se deshace y se
//     devuelve un error 503 sin efectos, tras avisar con OnFailure.
//
// Apagado, solo ejecuta fn. El resultado registrado es Success.
func (g Guard) Do(ctx context.Context, actor string, action Action, fn func(ctx context.Context) (target string, err error)) error {
	if !g.Enabled() {
		_, err := fn(ctx)
		return err
	}
	var tx Tx = noTx{}
	if g.Tx != nil {
		tx = g.Tx
	}
	err := tx.Do(ctx, func(tctx context.Context) error {
		target, err := fn(tctx)
		if err != nil {
			return err
		}
		return g.record(tctx, g.entry(tctx, actor, action, target, Success))
	})
	return g.Closed(ctx, action, err)
}

// Record escribe una entrada suelta (sin acción que deshacer) con fallo cerrado:
// si no se puede, devuelve el 503. Úsalo para lecturas auditadas.
func (g Guard) Record(ctx context.Context, actor string, action Action, target string, outcome Outcome) error {
	if !g.Enabled() {
		return nil
	}
	return g.Closed(ctx, action, g.record(ctx, g.entry(ctx, actor, action, target, outcome)))
}

// InTx escribe la entrada dentro de una transacción que el llamador ya abrió
// (p. ej. la baja de cuenta). El error conserva ErrWrite y el error original
// (con sus etiquetas transitorias); el llamador lo traduce con Closed al salir.
func (g Guard) InTx(tx context.Context, actor string, action Action, target string, outcome Outcome) error {
	if !g.Enabled() {
		return nil
	}
	return g.record(tx, g.entry(tx, actor, action, target, outcome))
}

// BestEffort escribe la entrada de un evento ya ocurrido que no se puede
// bloquear (p. ej. un refresh token reutilizado: la respuesta es 401 y la
// revocación de la familia no debe esperar). Un fallo se avisa con OnFailure y
// no se propaga.
func (g Guard) BestEffort(ctx context.Context, actor string, action Action, target string, outcome Outcome) {
	if !g.Enabled() {
		return
	}
	if err := g.record(ctx, g.entry(ctx, actor, action, target, outcome)); err != nil && g.OnFailure != nil {
		g.OnFailure(ctx, action)
	}
}

// Closed traduce un error de una transacción que incluía una entrada: si viene
// de la bitácora (ErrWrite) es un 503 y avisa con OnFailure; si no, lo devuelve
// igual.
func (g Guard) Closed(ctx context.Context, a Action, err error) error {
	if err == nil || !errors.Is(err, ErrWrite) {
		return err
	}
	if g.OnFailure != nil {
		g.OnFailure(ctx, a)
	}
	return errUnavailable.Wrap(err)
}
