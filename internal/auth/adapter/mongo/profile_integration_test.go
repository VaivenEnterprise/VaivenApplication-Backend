//go:build integration

package mongo

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"

	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// rawUser lee el documento de users tal como está guardado.
func rawUser(t *testing.T, db *drv.Database, id string) bson.M {
	t.Helper()
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		t.Fatal(err)
	}
	var d bson.M
	if err := db.Collection(UsersCollection).FindOne(context.Background(), bson.D{{Key: "_id", Value: oid}}).Decode(&d); err != nil {
		t.Fatal(err)
	}
	return d
}

func testAvatar(userID, id string) *images.Image {
	return &images.Image{
		PublicID: "vaiven/staging/avatar/" + userID + "/" + id,
		Width:    400, Height: 400, Format: "webp", Bytes: 2048, Delivery: images.DeliveryPublic,
	}
}

// TestIntegrationProfileAvatarAndBio cubre spec 025 (T004): $set y $unset de
// avatar y bio sin null, teléfono cifrado intacto y la baja que los quita.
func TestIntegrationProfileAvatarAndBio(t *testing.T) {
	ctx := context.Background()
	db := newSchemaDB(t)
	repo := NewUserRepo(db).WithPIICipher(newPIITestRepo(t, piiTestKey, "", true).pii, true)
	ana, err := repo.Create(ctx, newUser("ana@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)

	phone, bio := "+525512345678", "Presto herramientas.\nCoyoacán"
	first := testAvatar(ana.ID, "a1")
	u, err := repo.UpdateProfile(ctx, ana.ID, usecase.ProfileChanges{Phone: &phone, AvatarImage: first, Bio: &bio}, now)
	if err != nil || u.Avatar == nil || *u.Avatar != *first || u.Bio == nil || *u.Bio != bio || u.Phone == nil || *u.Phone != phone {
		t.Fatalf("poner foto, bio y teléfono = %+v, %v", u, err)
	}
	raw := rawUser(t, db, ana.ID)
	if s, _ := raw["phone"].(string); !strings.HasPrefix(s, "v1:") || strings.Contains(s, "5512345678") {
		t.Errorf("el teléfono debe seguir cifrado (spec 024): %q", s)
	}
	var stored struct {
		Avatar avatarDoc `bson:"avatar"`
	}
	if b, err := bson.Marshal(raw); err != nil || bson.Unmarshal(b, &stored) != nil ||
		stored.Avatar.PublicID != first.PublicID || stored.Avatar.Delivery != "public" || stored.Avatar.Bytes != 2048 {
		t.Errorf("avatar guardado = %#v", raw["avatar"])
	}

	// Reemplazar la foto no toca la bio ni el teléfono.
	second := testAvatar(ana.ID, "a2")
	u, err = repo.UpdateProfile(ctx, ana.ID, usecase.ProfileChanges{AvatarImage: second}, now)
	if err != nil || u.Avatar.PublicID != second.PublicID || u.Bio == nil || u.Phone == nil {
		t.Fatalf("reemplazar foto = %+v, %v", u, err)
	}

	// Quitar foto y bio: $unset, nunca null (spec 021).
	u, err = repo.UpdateProfile(ctx, ana.ID, usecase.ProfileChanges{ClearAvatar: true, ClearBio: true}, now)
	if err != nil || u.Avatar != nil || u.Bio != nil || u.Phone == nil {
		t.Fatalf("quitar foto y bio = %+v, %v", u, err)
	}
	raw = rawUser(t, db, ana.ID)
	for _, k := range []string{"avatar", "bio"} {
		if _, ok := raw[k]; ok {
			t.Errorf("%s debe quitarse con $unset, quedó %#v", k, raw[k])
		}
	}

	// La baja quita foto, bio y teléfono (RF-08).
	if _, err = repo.UpdateProfile(ctx, ana.ID, usecase.ProfileChanges{AvatarImage: first, Bio: &bio}, now); err != nil {
		t.Fatal(err)
	}
	if err := repo.Deactivate(ctx, ana.ID, "deleted+"+ana.ID+"@vaiven.invalid", now); err != nil {
		t.Fatal(err)
	}
	raw = rawUser(t, db, ana.ID)
	for _, k := range []string{"avatar", "bio", "phone"} {
		if _, ok := raw[k]; ok {
			t.Errorf("tras la baja %s debe quitarse", k)
		}
	}
	got, err := repo.ByID(ctx, ana.ID)
	if err != nil || got.Avatar != nil || got.Bio != nil || got.Public().Avatar != nil {
		t.Errorf("tras la baja = %+v, %v", got, err)
	}
}

// TestIntegrationUsersSchemaAvatarAndBio comprueba el $jsonSchema estricto:
// acepta avatar y bio válidos y rechaza null y valores fuera de forma.
func TestIntegrationUsersSchemaAvatarAndBio(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	if err := db.CreateCollection(ctx, UsersCollection); err != nil {
		t.Fatal(err)
	}
	cmd := bson.D{
		{Key: "collMod", Value: UsersCollection},
		{Key: "validator", Value: bson.M{"$jsonSchema": adaptermongo.StrictSchema(UsersSchema())}},
		{Key: "validationLevel", Value: "strict"},
		{Key: "validationAction", Value: "error"},
	}
	if err := db.RunCommand(ctx, cmd).Err(); err != nil {
		t.Fatal(err)
	}
	base := func() bson.M {
		u := newUser("ana@example.com")
		d, err := toDoc(u)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := bson.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var m bson.M
		if err := bson.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		m["_id"] = bson.NewObjectID()
		m["email"] = bson.NewObjectID().Hex() + "@example.com"
		return m
	}
	good := base()
	good["avatar"] = toAvatarDoc(testAvatar("u1", "x"))
	good["bio"] = "Hola"
	if _, err := db.Collection(UsersCollection).InsertOne(ctx, good); err != nil {
		t.Fatalf("avatar y bio válidos rechazados: %v", err)
	}
	bad := map[string]func(m bson.M){
		"avatar null":       func(m bson.M) { m["avatar"] = nil },
		"bio null":          func(m bson.M) { m["bio"] = nil },
		"bio vacía":         func(m bson.M) { m["bio"] = "" },
		"bio larga":         func(m bson.M) { m["bio"] = strings.Repeat("a", 161) },
		"avatar privado":    func(m bson.M) { a := toAvatarDoc(testAvatar("u1", "x")); a.Delivery = "authenticated"; m["avatar"] = a },
		"avatar sin id":     func(m bson.M) { a := toAvatarDoc(testAvatar("u1", "x")); a.PublicID = ""; m["avatar"] = a },
		"avatar de formato": func(m bson.M) { a := toAvatarDoc(testAvatar("u1", "x")); a.Format = "gif"; m["avatar"] = a },
	}
	for name, mut := range bad {
		m := base()
		mut(m)
		if _, err := db.Collection(UsersCollection).InsertOne(ctx, m); err == nil {
			t.Errorf("%s: el esquema debe rechazarlo", name)
		}
	}
}
