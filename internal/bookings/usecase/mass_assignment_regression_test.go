package usecase

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
)

// Regresion SPEC-20 T054 (logica de negocio): el cliente no fija el precio ni
// el total. Solo CONFIRMA el total que el servidor calcula (acceptedTotalCents);
// cualquier otro valor se rechaza con quote_changed y no se crea la reserva.
func TestCreateClientCannotSetTotal(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	// 3 dias x 3000 = 9000; ningun otro total es aceptable.
	for _, accepted := range []int64{0, 1, 8999, 9001, 3000, 1 << 40, -9000} {
		_, err := e.svc.Create(ctx, req, CreateInput{
			QuoteInput:         QuoteInput{ItemID: "item1", Start: "2026-11-10", End: "2026-11-12", PaymentMode: domain.PaymentSplit5050},
			AcceptedTotalCents: accepted,
		})
		if !errors.Is(err, domain.ErrQuoteChanged) {
			t.Errorf("acceptedTotalCents=%d: err = %v, quiero quote_changed", accepted, err)
		}
	}
	if n := len(e.repo.bookings); n != 0 {
		t.Fatalf("no debio crearse ninguna reserva, hay %d", n)
	}
	// Con el total correcto la reserva guarda el precio del SERVIDOR y el
	// estado inicial pending; el dueño sale del objeto, no del cliente.
	v := create(t, e, req, "2026-11-10", "2026-11-12")
	b := v.Booking
	if b.Price.TotalCents != 9000 || b.Price.PricePerDayCents != 3000 || b.Status != domain.StatusPending ||
		b.OwnerID != "own" || b.RequesterID != req.ID {
		t.Errorf("reserva = %+v", b)
	}
}

// Los tipos de entrada del caso de uso no tienen campos para fijar precio,
// estado, dueño o pagos: no hay a que asignar desde el cuerpo HTTP.
func TestCreateInputHasNoPriceOrStateFields(t *testing.T) {
	forbidden := map[string]bool{"status": true, "ownerid": true, "requesterid": true, "pricepercentscents": true,
		"priceperdaycents": true, "totalcents": true, "payments": true, "id": true}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.Anonymous {
				walk(f.Type)
				continue
			}
			if forbidden[strings.ToLower(f.Name)] {
				t.Errorf("%s expone el campo %s", typ.Name(), f.Name)
			}
		}
	}
	walk(reflect.TypeOf(CreateInput{}))
}
