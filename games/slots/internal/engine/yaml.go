package engine

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

var (
	errFloat    = errors.New("不得用浮點數（分數寫成字串 \"p/q\"）")
	errMultiDoc = errors.New("一個檔只能有一份文件")
)

// decodeStrict 解一份 YAML：多出來的欄位、重複的鍵、多份文件、任何浮點數都是錯誤。
// 浮點數要另外擋：yaml 套件把 12.5 解進整數欄位時會默默捨去小數。
func decodeStrict(b []byte, v any) error {
	var node yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&node); err != nil {
		return fmt.Errorf("解析 YAML: %w", err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return errMultiDoc
	}
	if err := rejectFloats(&node); err != nil {
		return err
	}
	strict := yaml.NewDecoder(bytes.NewReader(b))
	strict.KnownFields(true)
	if err := strict.Decode(v); err != nil {
		return fmt.Errorf("解析 YAML: %w", err)
	}
	return nil
}

func rejectFloats(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!float" {
		return fmt.Errorf("第 %d 行的 %s: %w", n.Line, n.Value, errFloat)
	}
	for _, c := range n.Content {
		if err := rejectFloats(c); err != nil {
			return err
		}
	}
	return nil
}
