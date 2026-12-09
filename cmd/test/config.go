package main

import (
	"log"
	"os"
	"os/user"
	"path/filepath"

	"github.com/BurntSushi/toml"
	"github.com/je4/utils/v2/pkg/stashconfig"
	"github.com/ocfl-archive/filesystem/pkg/vfsrw"
	"github.com/ocfl-archive/indexer/v3/pkg/indexer"
)

type Config struct {
	ErrorTemplate string
	Indexer       indexer.IndexerConfig `toml:"indexer"`
	VFS           map[string]*vfsrw.VFS `toml:"vfs"`
	Log           stashconfig.Config    `toml:"log"`
}

func LoadConfig(fp string) *Config {
	currentUser, err := user.Current()
	if err != nil {
		log.Fatalln("cannot get current user", err)
	}
	var conf = &Config{
		Indexer: indexer.IndexerConfig{
			Siegfried: indexer.ConfigSiegfried{
				SignatureFile: filepath.Join(currentUser.HomeDir, "siegfried", "default.sig"),
			},
			TempDir: os.TempDir(),
		},
	}

	if _, err := toml.DecodeFile(fp, conf); err != nil {
		log.Fatalln("Error on loading config: ", err)
	}

	return conf
}
