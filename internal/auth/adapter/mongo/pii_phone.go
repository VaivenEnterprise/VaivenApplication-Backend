package mongo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Cifrado por campo del teléfono (spec 024, T031). El dominio y los casos de
// uso siguen viendo el teléfono en claro: solo este adaptador lo cifra al
// escribir y lo descifra al leer. El valor guardado es «v1:<id de llave>:
// <base64>» (AES-256-GCM, AAD = id de la cuenta + «|phone»); un valor sin ese
// prefijo es texto en claro heredado, que se devuelve tal cual y se re-cifra en
// la siguiente escritura o con `admin encrypt-pii`.

// phoneField es el nombre del campo dentro de la AAD.
const phoneField = "phone"

// phoneBatchSize es el tamaño de cada lote de escrituras de ReencryptPhones.
const phoneBatchSize = 500

// PIICipher es el cifrador de datos personales (lo implementa
// security.PIICipher).
type PIICipher interface {
	Encrypt(plain []byte, aad string) (string, error)
	Decrypt(text, aad string) ([]byte, error)
	// IsCurrent indica si el texto ya está cifrado con la llave actual.
	IsCurrent(text string) bool
}

// ErrPhoneUnreadable indica un teléfono guardado que no se puede descifrar
// (manipulado, de otra cuenta o llave desconocida). Nunca incluye el valor.
var ErrPhoneUnreadable = errors.New("users: teléfono ilegible")

// WithPIICipher configura el cifrado del teléfono. Con cipher nil el
// repositorio guarda en claro y no sabe leer valores cifrados. Con
// encryptWrites en false descifra lo ya cifrado pero escribe en claro (despliegue
// del código antes de activar la bandera).
func (r *UserRepo) WithPIICipher(c PIICipher, encryptWrites bool) *UserRepo {
	r.pii, r.piiWrites = c, encryptWrites && c != nil
	return r
}

func phoneAAD(id string) string { return id + "|" + phoneField }

// sealPhone cifra el teléfono para guardarlo (no-op si el cifrado de escritura
// está apagado o no hay teléfono).
func (r *UserRepo) sealPhone(id string, phone *string) (*string, error) {
	if phone == nil || !r.piiWrites {
		return phone, nil
	}
	sealed, err := r.pii.Encrypt([]byte(*phone), phoneAAD(id))
	if err != nil {
		return nil, fmt.Errorf("users: cifrar teléfono: %w", err)
	}
	return &sealed, nil
}

// openPhone devuelve el teléfono en claro: lo descifra si lleva el prefijo de
// versión y lo devuelve tal cual si es texto heredado.
func (r *UserRepo) openPhone(id string, stored *string) (*string, error) {
	if stored == nil || !isCiphertext(*stored) {
		return stored, nil
	}
	if r.pii == nil {
		return nil, ErrPhoneUnreadable
	}
	plain, err := r.pii.Decrypt(*stored, phoneAAD(id))
	if err != nil {
		return nil, ErrPhoneUnreadable
	}
	s := string(plain)
	return &s, nil
}

func isCiphertext(v string) bool { return strings.HasPrefix(v, "v1:") }

// PhoneReport son los conteos de ReencryptPhones. Nunca lleva valores ni ids.
type PhoneReport struct {
	// Scanned son las cuentas con teléfono revisadas.
	Scanned int64
	// Plain son los teléfonos en claro (heredados).
	Plain int64
	// OldKey son los cifrados con una llave que no es la actual.
	OldKey int64
	// Current son los ya cifrados con la llave actual.
	Current int64
	// Updated son los teléfonos que se escribieron (siempre 0 en dry-run).
	Updated int64
	// Unreadable son los que no se pudieron descifrar (no se tocan).
	Unreadable int64
}

// ReencryptPhones cifra con la llave actual los teléfonos en claro y re-cifra
// los de la llave anterior. Sin apply solo cuenta. Es idempotente (una segunda
// pasada no encuentra nada) y concurrente-segura: cada escritura exige que el
// valor siga siendo el leído. Requiere un cifrador configurado.
func (r *UserRepo) ReencryptPhones(ctx context.Context, apply bool) (PhoneReport, error) {
	var rep PhoneReport
	if r.pii == nil {
		return rep, errors.New("users: falta el cifrador de datos personales")
	}
	cur, err := r.col.Find(ctx, bson.D{{Key: phoneField, Value: bson.D{{Key: "$type", Value: "string"}}}},
		options.Find().SetProjection(bson.D{{Key: phoneField, Value: 1}}).SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return rep, fmt.Errorf("users: buscar teléfonos: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	var batch []drv.WriteModel
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		res, err := r.col.BulkWrite(ctx, batch, options.BulkWrite().SetOrdered(false))
		batch = batch[:0]
		if err != nil {
			return fmt.Errorf("users: escribir teléfonos cifrados: %w", err)
		}
		rep.Updated += res.ModifiedCount
		return nil
	}
	for cur.Next(ctx) {
		var d struct {
			ID    bson.ObjectID `bson:"_id"`
			Phone string        `bson:"phone"`
		}
		if err := cur.Decode(&d); err != nil {
			return rep, fmt.Errorf("users: leer teléfono: %w", err)
		}
		rep.Scanned++
		id := d.ID.Hex()
		var plain []byte
		switch {
		case !isCiphertext(d.Phone):
			rep.Plain++
			plain = []byte(d.Phone)
		case r.pii.IsCurrent(d.Phone):
			rep.Current++
			continue
		default:
			rep.OldKey++
			p, err := r.pii.Decrypt(d.Phone, phoneAAD(id))
			if err != nil {
				rep.Unreadable++
				rep.OldKey--
				continue
			}
			plain = p
		}
		if !apply {
			continue
		}
		sealed, err := r.pii.Encrypt(plain, phoneAAD(id))
		if err != nil {
			return rep, fmt.Errorf("users: cifrar teléfono: %w", err)
		}
		batch = append(batch, drv.NewUpdateOneModel().
			SetFilter(bson.D{{Key: "_id", Value: d.ID}, {Key: phoneField, Value: d.Phone}}).
			SetUpdate(bson.D{{Key: "$set", Value: bson.D{{Key: phoneField, Value: sealed}}}}))
		if len(batch) >= phoneBatchSize {
			if err := flush(); err != nil {
				return rep, err
			}
		}
	}
	if err := cur.Err(); err != nil {
		return rep, fmt.Errorf("users: recorrer teléfonos: %w", err)
	}
	return rep, flush()
}
