package parser

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

func parsePayloadYAML(data []byte) ([]string, error) {
	var doc struct {
		Payload *[]string `yaml:"payload"`
	}
	if err := yaml.Unmarshal(stripBOM(data), &doc); err != nil {
		return nil, ob.Wrapf(err, "decode payload yaml")
	}
	if doc.Payload == nil {
		return nil, ob.Errorf("yaml document has no payload list")
	}
	return *doc.Payload, nil
}

func stripBOM(data []byte) []byte {
	return []byte(strings.TrimPrefix(string(data), "\uFEFF"))
}
