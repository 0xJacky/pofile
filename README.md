# Pofile

[![Go Report Card](https://goreportcard.com/badge/github.com/0xJacky/pofile)](https://goreportcard.com/report/github.com/0xJacky/pofile)
[![Go Reference](https://pkg.go.dev/badge/github.com/0xJacky/pofile.svg)](https://pkg.go.dev/github.com/0xJacky/pofile)
[![License](https://img.shields.io/github/license/0xJacky/pofile)](https://github.com/0xJacky/pofile/blob/main/LICENSE)

A Gettext `.po` file parser written in Go.

## Features

- Parse po file headers into a structured format with easy access methods
- Full support for parsing po file elements:
  - Translator comments
  - Extracted comments
  - References
  - Flags
  - Message context (msgctxt)
  - Message ID (msgid)
  - Plural message ID (msgid_plural)
  - Translations (msgstr)
- Automatic handling of fuzzy translations
- Convert po files to map/dictionary format (suitable for JSON conversion)
- Command-line interface for translating po files, built for AI agents: short
  output, the code that uses each message, checked writes and minimal diffs

## Installation

### Library

```bash
go get github.com/0xJacky/pofile
```

### CLI Tool

With Homebrew:

```bash
brew install 0xjacky/tools/pofile
```

Or download the binary from [Releases](https://github.com/0xJacky/pofile/releases), or install from source:

```bash
go install github.com/0xJacky/pofile/cmd/pofile@latest
```

### Agent Skill

[`skills/pofile`](skills/pofile/SKILL.md) teaches an AI coding agent the
translation workflow of the CLI. Homebrew installs it next to the binary; link
it into the skills directory of your agent, for example:

```bash
ln -s "$(brew --prefix)/share/pofile/skills/pofile" ~/.claude/skills/pofile
```

## Usage

### Library Usage

```go
package main

import (
	"encoding/json"
	"fmt"
	"github.com/0xJacky/pofile"
	"log"
	"os"
)

func main() {
	// Parse a po file
	p, err := pofile.Parse("path/to/your.po")
	if err != nil {
		log.Fatalf("Failed to parse po file: %v", err)
	}
	
	// Access header information
	fmt.Printf("Language: %s\n", p.Header.Language)
	fmt.Printf("Custom header field: %v\n", p.Header.Get("X-Generator"))
	
	// Process translations
	for _, item := range p.Items {
		fmt.Printf("Original: %s\n", item.MsgId)
		fmt.Printf("Translation: %s\n", item.MsgStr[0])
	}
	
	// Convert to dictionary and save as JSON
	dict := p.ToDict()
	bytes, _ := json.MarshalIndent(dict, "", "  ")
	os.WriteFile("translations.json", bytes, 0644)
}
```

### Multiple Language Support

```go
package main

import (
	"encoding/json"
	"github.com/0xJacky/pofile"
	"log"
	"os"
	"path/filepath"
)

func main() {
	dict := make(pofile.Dict)
	languages := []string{"de", "en", "fr", "ja", "ko", "zh_TW"}
	
	for _, lang := range languages {
		poPath := filepath.Join("locale", lang, "LC_MESSAGES", "app.po")
		p, err := pofile.Parse(poPath)
		if err != nil {
			log.Printf("Failed to parse %s: %v", poPath, err)
			continue
		}
		dict[p.Header.Language] = p.ToDict()
	}
	
	bytes, _ := json.MarshalIndent(dict, "", "  ")
	os.WriteFile("all_translations.json", bytes, 0644)
}
```

### CLI Usage

The CLI is made for translating with little output, which is what an AI agent
needs: it lists what is left, shows each message next to the code that uses
it, writes translations back after checking them, and leaves every other line
of the catalog untouched. `<path>` is one `.po` file or a directory of them.

```bash
pofile stats <path>            # how much is left, per language
pofile list <path>             # the messages that need a translation
pofile show <path> <id>...     # a message, its translations and its code
pofile apply <path> < edits    # write translations from JSON
pofile check <path>            # verify placeholders and plural forms
```

`pofile <command> --help` describes every flag. All commands print JSON with
`--json`, and `--lang` / `--exclude` narrow a directory down to some languages.

#### Finding what to translate

```console
$ pofile list src/language --exclude en
@ de_DE,fr_FR,ru_RU
953714cc  "Uninstall %{name}? Its data and settings are removed."
7dc62207  "Logs: %{name}"
@ ru_RU
f095ff87  "%{count} location set separately" | plural "%{count} locations set separately"
# 3 of 4216 messages match --status todo
```

A message is listed once, however many languages lack it, and has the same id
in every catalog. Any unique prefix of an id is accepted. A line that starts
with `@` names the languages the messages below it are missing in.

#### Reading a message in context

```console
$ pofile show src/language d09af2b6 --lang zh_CN,de_DE --context 1
d09af2b6
  msgctxt: "Access list rule"
  msgid: "Note"
  untranslated: de_DE
  zh_CN: "备注"
  src/views/access_list/AccessListEditor.vue
     315                <span>{{ $gettext('Address or list') }}</span>
  >  316                <span>{{ $pgettext('Access list rule', 'Note') }}</span>
     317                <span />
```

The code is located through the `#:` references of the message. Catalogs that
are extracted without references work too: the source files of the git
repository are searched for the text. A message that is found nowhere is
probably no longer in use.

To translate a term the way it was translated before, search the catalogs:

```bash
pofile list src/language --status all --grep 'access list' --translations --lang de_DE
```

#### Writing translations

```bash
pofile apply src/language <<'JSON'
{"id": "953714cc", "msgstr": {"de_DE": "%{name} deinstallieren?", "fr_FR": "Désinstaller %{name} ?"}}
{"id": "7dc62207", "lang": "de_DE", "msgstr": "Protokolle: %{name}"}
{"id": "f095ff87", "lang": "ru_RU", "msgstr": ["%{count} локация", "%{count} локации", "%{count} локаций"]}
{"msgid": "Open", "msgctxt": "menu", "lang": "de_DE", "msgstr": "Öffnen"}
JSON
```

`msgstr` is a string, a list of plural forms, or an object of those by
language. Each translation is checked before it is written: it has to keep the
placeholders (`%{name}`, `{name}`, `%s`) and the leading and trailing line
breaks of the source text, and to give one form per plural of the language.
Translations that pass are written and the rest is reported, so only those
have to be sent again:

```console
applied 3, unchanged 0, failed 1 (src/language/de_DE.po, src/language/ru_RU.po)
failed  item 1 fr_FR 953714cc: %{nom} not in the source text (it has: %{name}); %{name} missing from the translation
```

`pofile set <path> <id> <msgstr>` writes a single translation. Both commands
rewrite only the `msgstr` lines of the messages they change, wrapped the way
GNU gettext wraps them, and clear the fuzzy flag unless told otherwise.

`pofile check <path>` runs the same checks over every translation of a
catalog and exits with status 1 when one fails, which makes it fit for CI.

#### Building translations.json

Convert a single po file to JSON:

```bash
pofile build --file path/to/file.po
```

Convert all po files in a directory:

```bash
pofile build --dir path/to/directory
```

## API Reference

### Core Types

#### Pofile
```go
type Pofile struct {
	Header Header
	Items  []Item
}

// Convert pofile to dictionary format
func (p *Pofile) ToDict() Dict
```

#### Header
```go
type Header struct {
	ProjectIdVersion        string     `key:"Project-Id-Version"`
	ReportMsgBugsTo         string     `key:"Report-Msgid-Bugs-To"`
	POTCreationDate         *time.Time `key:"POT-Creation-Date"`
	PORevisionDate          *time.Time `key:"PO-Revision-Date"`
	LastTranslator          string     `key:"Last-Translator"`
	Language                string     `key:"Language"`
	LanguageTeam            string     `key:"Language-Team"`
	ContentType             string     `key:"Content-Type"`
	ContentTransferEncoding string     `key:"Content-Transfer-Encoding"`
	PluralForms             string     `key:"Plural-Forms"`
}

// Get custom header field
func (h *Header) Get(key string) interface{}
```

#### Item
```go
type Item struct {
	TranslatorComments []string
	ExtractedComments  []string
	Reference          []string
	Flags              []string
	Msgctxt            string
	MsgId              string
	MsgIdPlural        string
	MsgStr             []string
}
```

### Main Functions

```go
// Parse a .po file at the specified path
func Parse(path string) (p *Pofile, err error)

// Parse the text of a .po file
func ParseText(text string) (p *Pofile, err error)
```

Obsolete entries (`#~`) are left out. A malformed catalog is rejected with an
error that names the line, for example `line 12: msgstr: expected a quoted
string, got Hallo`.

## License

MIT
