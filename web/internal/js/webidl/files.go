package webidl

import (
	"encoding/json"
	"fmt"
	"os"
)

// GenerateFiles generates bindings for IDL files, with the config in
// the JSON file config.
func GenerateFiles(config string, files ...string) ([]byte, error) {
	b, err := os.ReadFile(config)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %v", config, err)
	}
	srcs := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		srcs[f] = string(b)
	}
	f, err := Parse(srcs, files...)
	if err != nil {
		return nil, err
	}
	return Generate(f, &cfg)
}
