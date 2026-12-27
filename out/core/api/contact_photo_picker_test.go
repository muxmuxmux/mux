package api

import (
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func TestContactPhotoPersistsAcrossRestartAndFailedReplacement(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	config := Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"none"}}
	start := func() *Core {
		t.Helper()
		c, err := New(config)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := start()
	t.Cleanup(func() { c.Shutdown() })
	addContact := func(native string) int64 {
		t.Helper()
		id, _, err := c.Store.EnsureIdentity(c.ctx, "androidcontacts", native, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.people.Recompute(c.ctx); err != nil {
			t.Fatal(err)
		}
		person, _, _, err := c.Store.PersonOfIdentity(c.ctx, id)
		if err != nil || person == 0 {
			t.Fatalf("contact fixture: person=%d err=%v", person, err)
		}
		return person
	}
	person, other := addContact("crop-fixture-a"), addContact("crop-fixture-b")
	read := func(id int64) personView {
		t.Helper()
		var p personView
		if err := json.Unmarshal(call(t, c, "person.get", map[string]int64{"person_id": id}), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	path := filepath.Join(t.TempDir(), "avatar.jpg")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = jpeg.Encode(file, image.NewRGBA(image.Rect(0, 0, 32, 32)), nil)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("writing crop: %v, %v", err, closeErr)
	}
	call(t, c, "person.set_photo", map[string]any{"person_id": person, "path": path})
	chosen := read(person)
	if chosen.Photo == nil || chosen.Photo.Blob == "" || chosen.Avatar != chosen.Photo.Blob {
		t.Fatal("person.get did not return the custom photo")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.handlePeople("person.set_photo", mustContactPhotoParams(t, map[string]any{"person_id": person, "path": path})); err == nil {
		t.Fatal("missing replacement file was accepted")
	}
	if p := read(person); p.Photo == nil || p.Photo.Blob != chosen.Photo.Blob || p.Avatar != chosen.Avatar {
		t.Fatal("failed replacement changed the saved photo")
	}
	c.Shutdown()
	c = start()
	if p := read(person); p.Photo == nil || p.Photo.Blob != chosen.Photo.Blob || p.Avatar != chosen.Avatar {
		t.Fatal("reopened profile lost the saved photo")
	}
	var stored struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(call(t, c, "media.path", map[string]string{"uri": chosen.Avatar}), &stored); err != nil {
		t.Fatal(err)
	}
	reopened, err := os.Open(stored.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if image, err := jpeg.Decode(reopened); err != nil || image.Bounds().Dx() != 32 || image.Bounds().Dy() != 32 {
		t.Fatalf("persisted crop could not be decoded at the expected size: %v", err)
	}
	if p := read(other); p.Photo != nil || p.Avatar == chosen.Avatar {
		t.Fatal("photo applied to a different contact")
	}
	call(t, c, "person.set_photo", map[string]int64{"person_id": person})
	if p := read(person); p.Photo != nil || p.Avatar == chosen.Avatar {
		t.Fatal("Automatic kept the custom photo selected")
	}
}

func mustContactPhotoParams(t *testing.T, params any) []byte {
	t.Helper()
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
