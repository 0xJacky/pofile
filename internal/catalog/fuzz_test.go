package catalog

import (
	"os"
	"testing"
)

// Catalogs come from outside, plugins and translators alike, so no input
// may crash the parser, and whatever it accepts it must be able to write
// back and to edit.
func FuzzParse(f *testing.F) {
	golden, err := os.ReadFile("testdata/msgcat.po")
	if err != nil {
		f.Fatal(err)
	}
	seeds := []string{
		sample,
		string(golden),
		"",
		"msgid",
		"msgid \"\\",
		"msgstr[9] \"\\x\"",
		"\ufeffmsgctxt \"a\"\r\nmsgid \"b\"\r\nmsgid_plural \"c\"\r\nmsgstr[0] \"\\101\\x41\"",
		"#, fuzzy\n#| msgid \"a\"\n#~ msgid \"b\"\n#~ msgstr \"c\"\n#",
		"domain \"x\"\nmsgid \"\"\nmsgstr \": \\nPlural-Forms: nplurals=99999999999999999999;\"",
	}
	for _, seed := range seeds {
		f.Add(seed, "translation -V %{n}:1\\\n")
	}

	f.Fuzz(func(t *testing.T, input, translation string) {
		file, err := Parse([]byte(input))
		if err != nil {
			return
		}
		if got := string(file.Bytes()); got != input {
			t.Fatalf("the catalog changed without an edit:\n%q\n%q", input, got)
		}
		file.Lang()
		nplurals := file.NPlurals()

		for _, e := range file.Entries {
			msgstr := []string{translation}
			if e.IsPlural() {
				msgstr = append(msgstr, translation+"\n"+translation)
			}
			Check(e, msgstr, nplurals)
			file.SetTranslation(e, msgstr, !e.IsFuzzy())
		}

		// What was written must read back as what was set.
		again, err := Parse(file.Bytes())
		if err != nil {
			t.Fatalf("the edited catalog does not parse: %v\n%q", err, file.Bytes())
		}
		if len(again.Entries) != len(file.Entries) {
			t.Fatalf("%d entries became %d\n%q", len(file.Entries), len(again.Entries), file.Bytes())
		}
		for i, e := range again.Entries {
			if e.MsgStr[0] != translation || e.MsgID != file.Entries[i].MsgID {
				t.Fatalf("entry %d reads back as %q\n%q", i, e.MsgStr, file.Bytes())
			}
		}
	})
}
