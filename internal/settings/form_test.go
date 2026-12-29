package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func find(t *testing.T, items []FormItem, id string) FormItem {
	t.Helper()
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("%q fehlt in %+v", id, items)
	return FormItem{}
}

func TestFormXML(t *testing.T) {
	const doc = "<?xml version=\"1.0\" encoding=\"utf-8\" ?>\n<rasp>\n  <!-- show it? -->\n  <show>True</show>\n  <max>5</max> <!-- of all -->\n\n" +
		"  <messages>\n    <rank>{#server}> A &amp; B</rank>\n    <song>a.ogg</song>\n    <song>b.ogg</song>\n    <empty></empty>\n    <none/>\n  </messages>\n</rasp>\n"
	items, err := Form(FormXML, doc)
	if err != nil || len(items) != 6 {
		t.Fatal(items, err)
	}
	if it := find(t, items, "show"); it.Kind != KindBool || it.Hint != "show it?" {
		t.Error(it)
	}
	if it := find(t, items, "max"); it.Hint != "of all" {
		t.Error(it)
	}
	if it := find(t, items, "messages > rank"); it.Value != "{#server}> A & B" || it.Hint != "" {
		t.Error(it)
	}
	out, err := SetForm(FormXML, doc, map[string]string{"show": "false", "messages > rank": "<b> & 'c'", "messages > song #2": "neu.ogg", "messages > empty": "x"})
	want := strings.NewReplacer("True", "False", "{#server}> A &amp; B", "&lt;b&gt; &amp; 'c'", "b.ogg", "neu.ogg", "<empty></empty>", "<empty>x</empty>").Replace(doc)
	if err != nil || out != want {
		t.Error(out, err)
	}
	if _, err := SetForm(FormXML, doc, map[string]string{"gibtsnicht": "1"}); err == nil {
		t.Error("ein fehlender Wert ging durch")
	}
}

func TestFormPHP(t *testing.T) {
	const doc = `<?php
//#### Features ####//

// Set to true
// for ranks
$ranks = true;
$mail = 'a\'b';  // contact
$color = "$x";
$sum = 1 + 2;
$list = array(1, 2);
$ratios = array(
	0 => 0.4,  // endround
	'skip' => 1  // last
);
if ($ranks) {
	$inner = -3;
}
function f() { $hidden = 1; }
?>
`
	items, err := Form(FormPHP, doc)
	if err != nil || len(items) != 5 {
		t.Fatal(items, err)
	}
	if it := find(t, items, "ranks"); it.Hint != "Set to true for ranks" {
		t.Error(it)
	}
	if it := find(t, items, "mail"); it.Value != "a'b" || it.Hint != "contact" {
		t.Error(it)
	}
	if it := find(t, items, "ratios > 0"); it.Hint != "endround" {
		t.Error(it)
	}
	find(t, items, "inner")
	out, err := SetForm(FormPHP, doc, map[string]string{"mail": `x'; exec("y"); \`, "ratios > skip": "0,5", "ranks": "false"})
	want := strings.NewReplacer(`'a\'b'`, `'x\'; exec("y"); \\'`, "'skip' => 1", "'skip' => 0.5", "ranks = true", "ranks = false").Replace(doc)
	if err != nil || out != want {
		t.Error(out, err)
	}
	if _, err := SetForm(FormPHP, doc, map[string]string{"inner": "1; exit"}); err == nil {
		t.Error("Code ging als Zahl durch")
	}
}

func TestFormJS(t *testing.T) {
	const doc = "const p = tm.utils.palette\n\nexport default {\n  /** Limit for\n   * records */\n  limit: 30, // of all\n  isEnabled: true,\n  time: 3 * 60,\n" +
		"  aliases: ['a', 'b'],\n  messages: {\n    win: `${p.record}#{name} won`,\n    lose: 'It\\'s over',\n    two: `a` + `b`\n  },\n  servers: [{\n    name: 'eins'\n  }, {\n    name: 'zwei'\n  }]\n}\n"
	items, err := Form(FormJS, doc)
	if err != nil || len(items) != 6 {
		t.Fatal(items, err)
	}
	if it := find(t, items, "limit"); it.Hint != "Limit for records" {
		t.Error(it)
	}
	if it := find(t, items, "messages > lose"); it.Value != "It's over" {
		t.Error(it)
	}
	out, err := SetForm(FormJS, doc, map[string]string{"messages > win": "${p.record}Sieg", "servers 2 > name": `a\'b`})
	want := strings.NewReplacer("#{name} won", "Sieg", "'zwei'", `'a\\\'b'`).Replace(doc)
	if err != nil || out != want {
		t.Error(out, err)
	}
	for _, bad := range []string{"${process.exit()}", "a`+b", "${"} {
		if _, err := SetForm(FormJS, doc, map[string]string{"messages > win": bad}); err == nil {
			t.Errorf("%s ging durch", bad)
		}
	}
	items, err = Form(FormJS, `{"a": {"b": 1, "c": [1, 2]}, "d": "x"}`)
	if err != nil || len(items) != 2 || items[0].ID != "a > b" {
		t.Error(items, err)
	}
}

// TestFormReal reads the files of a real controller: GSW_FORMS=folder.
func TestFormReal(t *testing.T) {
	dir := os.Getenv("GSW_FORMS")
	if dir == "" {
		t.Skip("GSW_FORMS fehlt")
	}
	for glob, format := range map[string]string{"*.xml": FormXML, "*.php": FormPHP, "*.js": FormJS} {
		files, _ := filepath.Glob(filepath.Join(dir, glob))
		for _, f := range files {
			b, _ := os.ReadFile(f)
			items, err := Form(format, string(b))
			if err != nil {
				t.Errorf("%s: %v", f, err)
				continue
			}
			for _, it := range items {
				v := map[string]string{KindBool: "true", KindNumber: "7", KindText: "Neu $f00x"}[it.Kind]
				if _, err := SetForm(format, string(b), map[string]string{it.ID: v}); err != nil {
					t.Errorf("%s %s: %v", f, it.ID, err)
				}
			}
			hint := ""
			if len(items) > 0 {
				hint = items[0].ID + "=" + items[0].Value + " // " + items[0].Hint
			}
			t.Logf("%s: %d %s", filepath.Base(f), len(items), hint)
		}
	}
}
