package ssh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStoreV1MigrationToV2(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "store.json")

	managedV1 := StoredHostV1{
		Address: StoredAddressV1{
			Host: "localhost",
			User: "anna",
			Key:  StoredKeyV1{Kind: "managed"},
		},
		HostKeys:  []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMJisdjhOE8uazpIcQL5GaHK6ZUG4lN3O0mlesuTlkOQ"},
		Token:     "token-1",
		PublicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJYvTzDFWJ2bCvBMaxBVtOHDRKLsB4q5IOiaPjEr8jcB p4-ssh-x",
		Revision:  3,
		Retired:   []RetiredSecret{{Token: "token-0", PublicKey: "ssh-ed25519 AAAA p4-ssh-old"}},
	}
	systemV1 := StoredHostV1{
		Address: StoredAddressV1{
			Host: "box",
			Port: 2222,
			Key:  StoredKeyV1{Kind: "system", IdentityFile: "/keys/id"},
		},
		HostKeys:  []string{},
		Token:     "",
		PublicKey: "",
		Revision:  1,
		Retired:   []RetiredSecret{},
	}

	v1File := struct {
		Version int                     `json:"version"`
		Hosts   map[string]StoredHostV1 `json:"hosts"`
	}{
		Version: 1,
		Hosts: map[string]StoredHostV1{
			"managed": managedV1,
			"system":  systemV1,
		},
	}
	raw, err := json.Marshal(v1File)
	if err != nil {
		t.Fatalf("marshal v1: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}

	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("OpenFileStore: %v", err)
	}

	gotManaged, ok, err := store.Get(ctx, "managed")
	if err != nil || !ok {
		t.Fatalf("Get managed: ok=%v err=%v", ok, err)
	}
	wantManaged := StoredHost{
		Address:  SSHAddress{Host: "localhost", User: "anna"},
		HostKeys: managedV1.HostKeys,
		SignIn:   StoredSignIn{Kind: SignInManaged, Token: "token-1", PublicKey: managedV1.PublicKey},
		Revision: 3,
		Retired:  managedV1.Retired,
	}
	if !reflect.DeepEqual(gotManaged, wantManaged) {
		t.Fatalf("migrated managed host mismatch:\ngot:  %+v\nwant: %+v", gotManaged, wantManaged)
	}

	gotSystem, ok, err := store.Get(ctx, "system")
	if err != nil || !ok {
		t.Fatalf("Get system: ok=%v err=%v", ok, err)
	}
	wantSystem := StoredHost{
		Address:  SSHAddress{Host: "box", Port: 2222},
		HostKeys: []string{},
		SignIn:   StoredSignIn{Kind: SignInSystem, IdentityFile: "/keys/id"},
		Revision: 1,
		Retired:  []RetiredSecret{},
	}
	if !reflect.DeepEqual(gotSystem, wantSystem) {
		t.Fatalf("migrated system host mismatch:\ngot:  %+v\nwant: %+v", gotSystem, wantSystem)
	}

	// Absent host via At returns blank host; Set + reload persists v2 cleanly; Clear removes it.
	blank, err := store.At(ctx, "absent")
	if err != nil || blank.Address.Host != "" || blank.SignIn.Kind != SignInSystem {
		t.Fatalf("At(absent) = %+v, err=%v", blank, err)
	}
	if err := store.Set(ctx, "managed", wantManaged); err != nil {
		t.Fatalf("Set: %v", err)
	}
	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen v2: %v", err)
	}
	again, ok, err := reopened.Get(ctx, "managed")
	if err != nil || !ok || !reflect.DeepEqual(again, wantManaged) {
		t.Fatalf("reopened Get managed = (%+v, %v, %v)", again, ok, err)
	}
	if err := reopened.Clear(ctx, "managed"); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if _, ok, _ := reopened.Get(ctx, "managed"); ok {
		t.Fatalf("expected managed host cleared")
	}
}
