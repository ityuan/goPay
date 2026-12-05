package system

import (
	"strings"
	"testing"
)

func TestCatalogMetadataValidation(t *testing.T) {
	id := strings.Repeat("a", 32)
	f := CatalogFile{FileID: id, ObjectKey: "files/" + id, Filename: "statement.csv", MIME: "text/plain", Size: 100, SHA: strings.Repeat("0", 64), ActorID: 1}
	if !validCatalog(f) {
		t.Fatal("valid metadata rejected")
	}
	for _, name := range []string{"../bad", "..", "bad\\name", "bad\nname", ""} {
		v := f
		v.Filename = name
		if validCatalog(v) {
			t.Fatal("unsafe filename accepted", name)
		}
	}
	v := f
	v.ObjectKey = "reconciliation/" + id
	if validCatalog(v) {
		t.Fatal("wrong object namespace accepted")
	}
	v = f
	v.MIME = "text/html"
	if validCatalog(v) {
		t.Fatal("active document MIME accepted")
	}
}
