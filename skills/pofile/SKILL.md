---
name: pofile
description: Translates gettext .po catalogs through the `pofile` CLI without reading the files themselves — lists what is untranslated or fuzzy across all languages, shows each message next to the code that uses it, looks up how a term was translated before, writes translations back after checking placeholders and plural forms, and verifies whole catalogs. Use when the user asks to translate or review translations, fill in missing strings, fix placeholders or plural forms, or check i18n catalogs — 翻译, 补翻译, 未翻译, 多语言, 国际化, i18n, gettext, vue3-gettext, msgid, msgstr, .po, .pot, 占位符, 复数形式. Not for extracting strings from code (that is the project's own extract step) and not for JSON or YAML locale files.
---

# pofile CLI

`pofile` 让你不读 `.po` 文件就能完成翻译：只拿到需要处理的消息、它在代码里的用法、已有译法，写回时只改对应的 `msgstr` 行。**不要用 Read / Edit 直接读写 `.po` 文件**，一个目录文件上万行，读一遍就耗掉大半上下文，手改还容易弄坏占位符和折行。

没有命令时：`brew install 0xjacky/tools/pofile`。版本：`pofile --version`。

`<path>` 是一个 `.po` 文件，或放着各语言 `.po` 的目录（如 `app/src/language`）。

## 流程

1. `pofile stats <path>`：每种语言还剩多少。
   某个语言几乎全空、其余语言基本译完，说明它是源语言的镜像（通常是 `en`），后面每条命令加 `--exclude en`，不要去翻它。
2. `pofile list <path> --exclude en`：待处理的消息，每条一行。
   以 `@` 开头的行是下面这些消息所缺的语言。默认 50 条，`--offset` 翻页，`--lang de_DE` 只看某个语言。
3. `pofile show <path> <id>... --lang zh_CN,de_DE`：一次给多个 id。
   输出原文全文、msgctxt、其他语言的现有译文、复数消息在每种语言需要几个形式，以及使用这条消息的代码片段。**先读代码片段再翻**：同一个 "Open" 在按钮上和在状态栏里译法不同。
   `code: not found` 表示代码里已经找不到这条消息，多半是残留条目，告诉用户，不要花力气翻。
4. 查已有译法，保持术语一致：
   `pofile list <path> --status all --grep 'upstream' --translations --lang zh_CN --limit 10`
5. 写回，用 `apply` 一次提交多条、多种语言：
   ```sh
   pofile apply <path> <<'JSON'
   {"id": "953714cc", "msgstr": {"de_DE": "%{name} deinstallieren?", "fr_FR": "Désinstaller %{name} ?"}}
   {"id": "f095ff87", "lang": "ru_RU", "msgstr": ["%{count} файл", "%{count} файла", "%{count} файлов"]}
   JSON
   ```
   `msgstr` 可以是字符串、复数形式的数组，或按语言分组的对象。`id` 用任意唯一前缀即可，也可以改用 `"msgid"`（加 `"msgctxt"`）精确指定。
6. `pofile check <path> --exclude en`：全量校验，退出码 1 表示有错。交付前跑一遍。

## 写回时的规则

- 每条译文写入前会校验，没过的逐条报原因，过了的照常写入。**只重发失败的那几条**，不要整批重来。
- 占位符必须原样保留：`%{name}`、`{0}`、`%s`、`%d`。可以调整位置，不能改名、翻译或漏掉；百分号不能写成全角 `％`。
- 原文首尾有换行，译文也要有；首尾空格同理（只是警告，但通常是拼接用的，照抄）。
- 复数消息要给够形式，数量看 `show` 里的 `plural forms`：中文日文 1 个，英德法 2 个，俄语乌克兰语 3 个，阿拉伯语 6 个。
- 没把握的译文加 `"fuzzy": true`，它不会在界面上生效，留给人复核。确认一条 fuzzy 译文无误时，把同样的 msgstr 再 `apply` 一次即可清掉标记。
- 清空译文：`"msgstr": ""`。
- `--dry-run` 只校验不写；`--force` 跳过校验，除非用户明确要求否则不用。
- 单条修改也可以用 `pofile set <path> <id> '<msgstr>' --lang de_DE`；文本里有引号或换行时用 `apply`，避免 shell 转义出错。

## 其他

- 所有命令都支持 `--json`，需要脚本处理时用。
- `list` 默认截断长文本，要全文用 `--full` 或直接 `show`。
- `show` 找代码时只读项目内、git 没忽略的文件。源码不在目录文件所在的仓库里时用 `--src <dir>` 指定。
- 同一目录下有两个同语言的 `.po` 时会报错，把 `<path>` 指到具体文件。
- 新字符串进不了目录文件属于提取环节的事（如 `pnpm gettext:extract`），不归这个工具管。
- 写完之后 `git diff --stat` 应当只有被翻译的那些行；出现大片无关改动说明有别的工具重排了文件，停下来告诉用户。
