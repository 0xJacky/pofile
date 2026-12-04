package pofile

import (
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/0xJacky/pofile/internal/catalog"
	"github.com/itchyny/timefmt-go"
	"github.com/pkg/errors"
)

// Deprecated: these were the states of a former parser and are not used
// anymore. They are kept so that code referring to them still compiles.
const (
	MSGID = iota
	MSGIDPLURAL
	MSGSTR
	MSGCTXT
	COMPLATE
)

func Parse(path string) (p *Pofile, err error) {
	var bytes []byte
	bytes, err = os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrap(err, "parse read file error")
	}
	text := string(bytes)

	p, err = ParseText(text)
	return
}

// ParseText parses a catalog in PO format. Obsolete entries are left out. The
// error of a malformed catalog names the line that is wrong.
func ParseText(text string) (p *Pofile, err error) {
	file, err := catalog.Parse([]byte(text))
	if err != nil {
		return nil, err
	}

	p = &Pofile{Header: parseHeader(file.Header)}
	for _, entry := range file.Entries {
		// A context alone does not make a message.
		if entry.MsgID == "" {
			continue
		}
		p.Items = append(p.Items, Item{
			TranslatorComments: entry.Comments,
			ExtractedComments:  entry.Extracted,
			Reference:          entry.References,
			Flags:              entry.Flags,
			Msgctxt:            entry.Msgctxt,
			MsgId:              entry.MsgID,
			MsgIdPlural:        entry.MsgIDPlural,
			MsgStr:             entry.MsgStr,
		})
	}
	return p, nil
}

// parseHeader fills the fields of a Header from the text of the header entry.
// Each field names its header key in its "key" tag.
func parseHeader(text string) Header {
	h := Header{rawText: text}
	v := reflect.ValueOf(&h).Elem()
	for i := 0; i < v.NumField(); i++ {
		key := v.Type().Field(i).Tag.Get("key")
		value, ok := catalog.HeaderField(text, key)
		if key == "" || !ok {
			continue
		}
		switch field := v.Field(i).Addr().Interface().(type) {
		case *string:
			*field = value
		case **time.Time:
			if t, err := timefmt.Parse(value, "%Y-%m-%d %H:%M%z"); err == nil {
				*field = &t
			}
		}
	}
	return h
}

// Get returns the value of a header field as a string, or nil when the header
// has no such field.
func (h *Header) Get(key string) interface{} {
	value, ok := catalog.HeaderField(h.rawText, key)
	if !ok {
		return nil
	}
	return value
}

func (item *Item) isFuzzy() bool {
	return slices.Contains(item.Flags, "fuzzy")
}

func (p *Pofile) ToDict() (dict Dict) {
	dict = make(Dict)
	for _, item := range p.Items {
		if item.isFuzzy() {
			continue
		}

		//fmt.Println("Msgctxt", item.Msgctxt)
		//fmt.Println("MsgId", item.MsgId)
		//fmt.Println("MsgIdPlural", item.MsgIdPlural)
		//fmt.Println("MsgStr", item.MsgStr)
		var tmp interface{}
		if len(item.MsgStr) == 1 {
			tmp = item.MsgStr[0]
		} else if len(item.MsgStr) > 1 {
			var msgStrSlice []string
			msgStrSlice = append(msgStrSlice, item.MsgStr...)
			tmp = msgStrSlice
		}
		dict.set(item.MsgId, item.Msgctxt, tmp)
	}
	return
}

// set stores a translation in the vue3-gettext layout. A msgid without any
// context maps straight to its translation. Once a msgid has a context, it maps
// to a Dict keyed by context, and the context-free translation lives under "".
func (d Dict) set(msgId, msgctxt string, msgStr any) {
	contexts, isContextual := d[msgId].(Dict)
	if msgctxt == "" && !isContextual {
		d[msgId] = msgStr
		return
	}

	if !isContextual {
		contexts = make(Dict)
		if existing, ok := d[msgId]; ok {
			contexts[""] = existing
		}
		d[msgId] = contexts
	}
	contexts[msgctxt] = msgStr
}
