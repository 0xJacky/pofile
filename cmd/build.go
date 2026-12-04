package cmd

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xJacky/pofile"

	"github.com/spf13/cobra"
)

func newBuildCmd() *cobra.Command {
	var dir, file string
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build translations.json",
		Long:  `Build translations.json from po file(s)`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case dir != "":
				return buildFromDir(dir)
			case file != "":
				return buildFromFile(file)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&dir, "dir", "d", "", "input a directory")
	cmd.Flags().StringVarP(&file, "file", "p", "", "input a po file")
	return cmd
}

func buildFromDir(dir string) error {
	dict := make(pofile.Dict)
	err := filepath.Walk(dir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(info.Name(), ".po") {
			p, err := pofile.Parse(path)
			if err != nil {
				return err
			}
			dict[p.Header.Language] = p.ToDict()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return writeTranslations(dict)
}

func buildFromFile(file string) error {
	p, err := pofile.Parse(file)
	if err != nil {
		return err
	}
	return writeTranslations(pofile.Dict{p.Header.Language: p.ToDict()})
}

func writeTranslations(dict pofile.Dict) error {
	bytes, err := json.Marshal(dict)
	if err != nil {
		return err
	}
	return os.WriteFile("translations.json", bytes, 0644)
}
