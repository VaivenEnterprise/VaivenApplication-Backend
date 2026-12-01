//go:build integration

package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	auditmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/config"
)

// Spec 020, T011 y T012 (RF-06, RF-07, CA-02 a CA-04) con MongoDB real: este es
// el paso de verificación de la CI contra una base de pruebas. `audit-verify`
// sale con 0 con la cadena íntegra y con 1 ante cualquier manipulación; si la
// manipulación deja de detectarse, esta prueba falla y la CI queda en rojo.
func TestIntegrationAuditVerifyCommand(t *testing.T) {
	client, _ := testMongo(t)
	db := client.Database("vaiven_audit_verify")
	ctx := context.Background()
	if err := auditmongo.Provision(ctx, db); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	rec := auditmongo.New(db)
	for i := 1; i <= 5; i++ {
		e, err := audit.NewEntry("64ab0000000000000000000a", audit.IncidentClose, fmt.Sprintf("64ab00000000000000000%03d", i), time.Now(), "req-1", audit.Success)
		if err != nil {
			t.Fatal(err)
		}
		if err := rec.Record(ctx, e); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	load := func() (config.Config, error) { return config.Config{}, nil }
	open := func(context.Context, config.Config) (audit.Reader, func(), error) {
		return auditmongo.NewReader(db), func() {}, nil
	}
	verify := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		return runAuditVerify(args, &out, &errb, load, open), out.String(), errb.String()
	}

	code, out, _ := verify("--export-head")
	if code != auditVerifyOK || !strings.HasPrefix(out, "5 ") {
		t.Fatalf("cadena íntegra: code=%d out=%q", code, out)
	}
	anchor := strings.Fields(out)[1]
	if code, _, _ := verify("--head", anchor); code != auditVerifyOK {
		t.Fatalf("con ancla: %d", code)
	}

	// Tail borrado: la cadena restante es íntegra, pero el ancla ya no aparece.
	if _, err := db.Collection(auditmongo.Collection).DeleteOne(ctx, bson.D{{Key: "seq", Value: int64(5)}}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := verify("--head", anchor); code != auditVerifyTampered || !strings.Contains(errOut, "no aparece") {
		t.Fatalf("cola borrada: code=%d err=%q", code, errOut)
	}
	if code, _, _ := verify(); code != auditVerifyOK {
		t.Fatalf("sin ancla, la cadena restante es íntegra: %d", code)
	}

	// Registro modificado: sale con 1 e indica la posición.
	if _, err := db.Collection(auditmongo.Collection).UpdateOne(ctx, bson.D{{Key: "seq", Value: int64(2)}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "target", Value: "64ab0000000000000000ffff"}}}}); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := verify()
	if code != auditVerifyTampered || !strings.Contains(errOut, "seq=2") {
		t.Fatalf("modificado: code=%d err=%q", code, errOut)
	}
}
