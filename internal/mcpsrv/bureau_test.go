package mcpsrv

import (
	"alchidocs/internal/run"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModesBureau(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "dessin.docx")
	if e := os.WriteFile(p, []byte("contenu"), 0600); e != nil {
		t.Fatal(e)
	}
	run.AdditionalFormat = func(n string) bool { return filepath.Ext(n) == ".docx" }
	called := false
	run.AdditionalPDF = func(context.Context, string) ([]byte, string, string, error) {
		called = true
		return nil, "", "refus témoin", nil
	}
	t.Cleanup(func() { run.AdditionalFormat = nil; run.AdditionalPDF = nil })
	cs := connect(t, root)
	list, e := cs.ListTools(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, tool := range list.Tools {
		data, err := json.Marshal(tool.InputSchema)
		if err != nil || !strings.Contains(string(data), "uniquement les images") || !strings.Contains(tool.Description, "uniquement les images") || strings.Contains(tool.Description, "merges files") {
			t.Error(tool.Name, "regroupement ambigu", err)
		}
		if !strings.Contains(tool.Description, run.BureauLabel) || strings.Contains(tool.Description, "No Internet access") || !strings.Contains(tool.Description, "docx") || strings.Contains(tool.Description, "only images") {
			t.Error(tool.Name)
		}
	}
	args := map[string]any{"in": root, "errors": filepath.Join(root, "rejets")}
	if r, s := call(t, cs, "convert_folder", args); r.IsError || called || !exists(p) {
		t.Fatal(s)
	}
	args["bureau"] = true
	if r, s := call(t, cs, "convert_folder", args); r.IsError || !called || !strings.Contains(s, "refus témoin") {
		t.Fatal(s)
	}
}

func TestSchemaImagesSeules(t *testing.T) {
	cs := connect(t, t.TempDir())
	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		data, err := json.Marshal(tool)
		if err != nil || strings.Contains(string(data), `"office"`) || strings.Contains(string(data), `"bureau"`) || !strings.Contains(string(data), "Merge files with the same base name") {
			t.Error(tool.Name, err)
		}
	}
}
