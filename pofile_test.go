package pofile

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPofile(t *testing.T) {
	p, err := Parse("test_data/app.po")
	if err != nil {
		log.Fatalln(err)
	}
	fmt.Println("Test Header")
	header := p.Header
	fmt.Println("ProjectIdVersion", header.ProjectIdVersion)
	fmt.Println("ReportMsgBugsTo", header.ReportMsgBugsTo)
	fmt.Println("POTCreationDate", header.POTCreationDate)
	fmt.Println("PORevisionDate", header.PORevisionDate)
	fmt.Println("LastTranslator", header.LastTranslator)
	fmt.Println("Language", header.Language)
	fmt.Println("LanguageTeam", header.LanguageTeam)
	fmt.Println("ContentType", header.ContentType)
	fmt.Println("ContentTransferEncoding", header.ContentTransferEncoding)
	fmt.Println("PluralForms", header.PluralForms)

	fmt.Println("==========")
	fmt.Println("Test Header.Get")
	fmt.Println(header.Get("X-Generator"))
	fmt.Println("==========")

	fmt.Println("Test Items")
	for _, item := range p.Items {
		fmt.Println("TranslatorComments", item.TranslatorComments)
		fmt.Println("ExtractedComments", item.ExtractedComments)
		fmt.Println("Reference", item.Reference)
		fmt.Println("Flags", item.Flags)
		fmt.Println("Msgctxt", item.Msgctxt)
		fmt.Println("MsgId", item.MsgId)
		fmt.Println("MsgIdPlural", item.MsgIdPlural)
		fmt.Println("MsgStr", item.MsgStr)
		fmt.Println("==========")
	}

	// Test Pofile ToDict
	bytes, _ := json.Marshal(p.ToDict())
	_ = os.WriteFile("test_data/output_test.json", bytes, 0644)

	fmt.Println("Test Pofile ToDict")
	fmt.Println(p.ToDict())
	dict := make(Dict)

	lang := []string{"de", "en", "fr", "ja", "ko", "zh_TW"}

	for _, v := range lang {
		p, err = Parse(filepath.Join("test_data/locale", v, "LC_MESSAGES", "app.po"))
		if err != nil {
			log.Fatalln(err)
		}
		dict[p.Header.Language] = p.ToDict()
	}

	bytes, _ = json.Marshal(dict)
	_ = os.WriteFile("test_data/translates.json", bytes, 0644)
}

func TestEscapeCharacters(t *testing.T) {
	p, err := Parse("test_data/escape_test.po")
	if err != nil {
		t.Fatalf("解析 PO 文件失败: %v", err)
	}

	// 验证转义字符正确处理
	expectedResults := map[string]string{
		"To confirm revocation, please type \"Revoke\" in the field below:": "要确认撤销，请在下面的字段中输入 \"撤销\"：",
		"The \"Settings\" menu":         "\"设置\" 菜单",
		"Click \"OK\" to continue":      "点击 \"确定\" 继续",
		"Use \"double quotes\" in text": "在文本中使用 \"双引号\"",
	}

	dict := p.ToDict()

	for expectedKey, expectedValue := range expectedResults {
		actualValue, exists := dict[expectedKey]
		if !exists {
			t.Errorf("字典中缺少键: %s", expectedKey)
			continue
		}

		if actualValue != expectedValue {
			t.Errorf("翻译不匹配:\n键: %s\n期望: %s\n实际: %s", expectedKey, expectedValue, actualValue)
		}
	}

	fmt.Println("转义字符处理测试通过")
}

func TestHeaderParsing(t *testing.T) {
	p, err := Parse("test_data/app.po")
	if err != nil {
		t.Fatalf("解析 PO 文件失败: %v", err)
	}

	// 验证头部字段正确解析
	if p.Header.Language != "zh_CN" {
		t.Errorf("Language 字段解析错误，期望: zh_CN，实际: %s", p.Header.Language)
	}

	if p.Header.LastTranslator != "Automatically generated" {
		t.Errorf("LastTranslator 字段解析错误，期望: Automatically generated，实际: %s", p.Header.LastTranslator)
	}

	if p.Header.ContentType != "text/plain; charset=UTF-8" {
		t.Errorf("ContentType 字段解析错误，期望: text/plain; charset=UTF-8，实际: %s", p.Header.ContentType)
	}

	// 验证 Header.Get 方法
	xGenerator := p.Header.Get("X-Generator")
	if xGenerator != "Poedit 3.0.1" {
		t.Errorf("X-Generator 获取错误，期望: Poedit 3.0.1，实际: %v", xGenerator)
	}

	fmt.Println("头部解析测试通过")
}

func TestToDictContext(t *testing.T) {
	p, err := ParseText(`msgid ""
msgstr ""
"Language: zh_CN\n"

msgid "Note"
msgstr "注意"

msgctxt "Access list rule"
msgid "Note"
msgstr "备注"

msgctxt "Access list rule"
msgid "Name"
msgstr "名称"

msgctxt "Menu"
msgid "Name"
msgstr "名字"

msgid "Name"
msgstr "姓名"

msgctxt "Menu"
msgid "Open"
msgstr "打开"
`)
	assert.NoError(t, err)

	dict := p.ToDict()

	// The context-free entry comes first and must survive the contextual one.
	assert.Equal(t, Dict{"": "注意", "Access list rule": "备注"}, dict["Note"])
	// Contexts must not overwrite each other, and a later plain entry joins them.
	assert.Equal(t, Dict{"Access list rule": "名称", "Menu": "名字", "": "姓名"}, dict["Name"])
	// A msgid that only exists with a context has no "" entry.
	assert.Equal(t, Dict{"Menu": "打开"}, dict["Open"])

	result, err := dict.Translate("Note")
	assert.NoError(t, err)
	assert.Equal(t, "注意", result)

	result, err = dict.Translate("Name")
	assert.NoError(t, err)
	assert.Equal(t, "姓名", result)

	result, err = dict.Translate("Open")
	var tErr *TranslateError
	assert.ErrorAs(t, err, &tErr)
	assert.Equal(t, "key_not_found", tErr.Type)
	assert.Equal(t, "Open", result)
}

func TestParseTextKeepsEntriesApart(t *testing.T) {
	p, err := ParseText(`msgid ""
msgstr ""
"Language: de\n"

# A comment that ends with a "quote"
#. Shown in the "File" menu,
#: src/App.vue:12 src/Menu.vue:7,
#: src/Other.vue:3
#, c-format, fuzzy
msgid "Open"
msgstr ""

#, fuzzy
#| msgid "Old text"
msgid "New text"
msgstr "Alter Text"

msgid "Path C:\\new"
msgstr "Pfad C:\\new\n"

#, fuzzy
#~ msgid "Gone"
#~ msgstr "Weg"
`)
	assert.NoError(t, err)
	assert.Equal(t, "de", p.Header.Language)

	assert.Equal(t, []Item{
		{
			TranslatorComments: []string{`A comment that ends with a "quote"`},
			ExtractedComments:  []string{`Shown in the "File" menu,`},
			Reference:          []string{"src/App.vue:12 src/Menu.vue:7", "src/Other.vue:3"},
			Flags:              []string{"c-format", "fuzzy"},
			MsgId:              "Open",
			// The comments of the next entry are not part of this msgstr.
			MsgStr: []string{""},
		},
		{Flags: []string{"fuzzy"}, MsgId: "New text", MsgStr: []string{"Alter Text"}},
		// An escaped backslash does not start a line break, and the flag of
		// the obsolete entry below does not make this one fuzzy.
		{MsgId: `Path C:\new`, MsgStr: []string{"Pfad C:\\new\n"}},
	}, p.Items)

	assert.Equal(t, Dict{`Path C:\new`: "Pfad C:\\new\n"}, p.ToDict())
}

func TestParseTextWithoutHeader(t *testing.T) {
	p, err := ParseText("msgid \"Hi\"\r\nmsgstr \"Hallo\"\r\n")
	assert.NoError(t, err)
	assert.Equal(t, Header{}, p.Header)
	assert.Nil(t, p.Header.Get("Language"))
	assert.Equal(t, Dict{"Hi": "Hallo"}, p.ToDict())

	p, err = ParseText("")
	assert.NoError(t, err)
	assert.Empty(t, p.Items)

	// A header line without a name belongs to no field.
	p, err = ParseText("msgid \"\"\nmsgstr \": odd\\nLanguage: de\\n\"\n")
	assert.NoError(t, err)
	assert.Equal(t, "de", p.Header.Language)
}

func TestParseTextReportsMalformedCatalogs(t *testing.T) {
	_, err := ParseText("msgid \"Hi\"\nmsgstr Hallo\n")
	assert.EqualError(t, err, "line 2: msgstr: expected a quoted string, got Hallo")

	_, err = Parse("test_data/missing.po")
	assert.ErrorContains(t, err, "parse read file error")
}

func TestToDictShapes(t *testing.T) {
	p, err := ParseText(`msgid ""
msgstr ""
"Language: ru\n"

msgid "%{n} file"
msgid_plural "%{n} files"
msgstr[0] "%{n} файл"
msgstr[1] "%{n} файла"
msgstr[2] "%{n} файлов"

#, fuzzy
msgid "Draft"
msgstr "Черновик"

msgid "Untranslated"
msgstr ""

msgid "Template only"
`)
	assert.NoError(t, err)

	assert.Equal(t, Dict{
		"%{n} file":     []string{"%{n} файл", "%{n} файла", "%{n} файлов"},
		"Untranslated":  "",
		"Template only": nil,
	}, p.ToDict())
}
