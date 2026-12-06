package main

import (
	"archive/zip"
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSafeName(t *testing.T) {
	cases := map[string]string{"../../secret.txt": "secret.txt", "folder\\file.txt": "folder/file.txt", " ": "file", ".": "file"}
	for in, want := range cases {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q)=%q, want %q", in, got, want)
		}
	}
}
func TestUploadAndStoreZip(t *testing.T) {
	dir := t.TempDir()
	s := &store{}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, e := mw.CreateFormFile("files", "hello.txt")
	if e != nil {
		t.Fatal(e)
	}
	io.WriteString(part, "hello sling")
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/upload?code=ABC123", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.URL.RawQuery = "code=ABC123"
	res := httptest.NewRecorder()
	uploadHandler(s, dir, "ABC123")(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("upload status=%d: %s", res.Code, res.Body.String())
	}
	items := s.list()
	if len(items) != 1 || items[0].name != "hello.txt" || items[0].size != 11 {
		t.Fatalf("unexpected item: %#v", items)
	}
	z := httptest.NewRecorder()
	downloadHandler(s, "ABC123")(z, httptest.NewRequest(http.MethodGet, "/api/download?code=ABC123", nil))
	zr, e := zip.NewReader(bytes.NewReader(z.Body.Bytes()), int64(z.Body.Len()))
	if e != nil {
		t.Fatal(e)
	}
	if len(zr.File) != 1 || zr.File[0].Method != zip.Store {
		t.Fatalf("expected one Store entry, got %#v", zr.File)
	}
	r, e := zr.File[0].Open()
	if e != nil {
		t.Fatal(e)
	}
	got, _ := io.ReadAll(r)
	if string(got) != "hello sling" {
		t.Fatalf("content=%q", got)
	}
}
func TestUploadRejectsWrongMethodAndEmptyBody(t *testing.T) {
	s := &store{}
	h := uploadHandler(s, t.TempDir(), "ABC123")
	req := httptest.NewRequest(http.MethodGet, "/api/upload?code=ABC123", nil)
	w := httptest.NewRecorder()
	h(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("wrong method status=%d", w.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/upload?code=ABC123", strings.NewReader("empty"))
	w = httptest.NewRecorder()
	h(w, req)
	if w.Code < 400 {
		t.Errorf("empty upload status=%d", w.Code)
	}
}
func TestUploadLeavesNoPartialFileOnMalformedMultipart(t *testing.T) {
	dir := t.TempDir()
	s := &store{}
	req := httptest.NewRequest(http.MethodPost, "/api/upload?code=ABC123", strings.NewReader("bad"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=broken")
	w := httptest.NewRecorder()
	uploadHandler(s, dir, "ABC123")(w, req)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("partial temp files remain: %v", entries)
	}
}

func TestAuthorizeRejectsMissingAndWrongCode(t *testing.T) {
	for _, url := range []string{"/api/status", "/api/status?code=wrong"} {
		w := httptest.NewRecorder()
		ok := authorize(w, httptest.NewRequest(http.MethodGet, url, nil), "ABC123")
		if ok || w.Code != http.StatusForbidden {
			t.Errorf("authorize(%q) = %v, %d", url, ok, w.Code)
		}
	}
}

func TestRandomCode(t *testing.T) {
	code, err := randomCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 8 {
		t.Fatalf("code length = %d, want 8", len(code))
	}
	for _, c := range code {
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')) {
			t.Fatalf("unexpected code character %q", c)
		}
	}
}
