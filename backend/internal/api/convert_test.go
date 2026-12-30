package api

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

// zipped is what is in a zip, by name.
func zipped(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if files[f.Name], err = io.ReadAll(r); err != nil {
			t.Fatal(err)
		}
		r.Close()
	}
	return files
}

func TestConvertToExcel(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "noa-convert")
	id := uploaded(t, c)
	f := c.converted(id, "xlsx")
	if f.Name != "a.xlsx" {
		t.Errorf("name = %s", f.Name)
	}
	sheet := string(zipped(t, c.call("GET", "/api/files/"+f.ID, nil, http.StatusOK))["xl/worksheets/sheet1.xml"])
	if !strings.Contains(sheet, ">Tiny PDF sample form<") || !strings.Contains(sheet, ">Newsletter<") {
		t.Errorf("sheet = %s", sheet)
	}
	picture := upload(c, "scan", picturePDF())
	if body := c.call("POST", "/api/pdfs/"+picture+"/convert?to=xlsx", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "no text") {
		t.Errorf("a scan: %s", body)
	}
}
