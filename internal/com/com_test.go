package com

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Con trỏ chỉ được đổi sang uintptr ngay trong danh sách tham số của lời gọi Windows. Đổi sớm hơn thì Go không biết nó còn được dùng:
// chuỗi có thể bị dọn mất, hay ngăn xếp dời chỗ mà Windows vẫn ghi vào chỗ cũ. Lỗi này không bao giờ lộ ra lúc chạy thử.
func TestPointersConvertedInCall(t *testing.T) {
	files := 0
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		files++
		argument := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			for _, a := range c.Args {
				argument[a] = true
			}
			if name, ok := c.Fun.(*ast.Ident); ok && name.Name == "uintptr" && !argument[c] {
				if inner, ok := c.Args[0].(*ast.CallExpr); ok {
					if p, ok := inner.Fun.(*ast.SelectorExpr); ok && p.Sel.Name == "Pointer" {
						t.Errorf("%s: đổi con trỏ sang uintptr ngoài lời gọi", set.Position(c.Pos()))
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil || files < 20 {
		t.Fatal(files, err)
	}
}
