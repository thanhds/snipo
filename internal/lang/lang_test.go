package lang

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestErrFollowsLanguage(t *testing.T) {
	defer func(old func() bool) { English = old }(English)
	slow, other := Err("chậm", "slow"), Err("chậm", "slow")
	for _, c := range []struct {
		english bool
		want    string
	}{{false, "chậm"}, {true, "slow"}} {
		English = func() bool { return c.english }
		if slow.Error() != c.want || fmt.Sprint(T("chậm", "slow")) != c.want {
			t.Errorf("tiếng Anh %v: %q", c.english, slow.Error())
		}
	}
	if wrapped := fmt.Errorf("x: %w", slow); !errors.Is(wrapped, slow) || errors.Is(wrapped, other) {
		t.Error("errors.Is phải nhận đúng lỗi, không nhận lỗi khác trùng chữ")
	}
}

var vietnamese = regexp.MustCompile(`[ăâđêôơưĂÂĐÊÔƠƯàáãèéìíòóõùúýÀÁÃÈÉÌÍÒÓÕÙÚÝẠ-ỹ]`)

// Câu nào hiện cho người dùng cũng phải có đủ hai thứ tiếng. Chuỗi tiếng Việt chỉ được đứng một mình trong nhật ký và vài chỗ nội bộ.
func TestEveryTextHasBothLanguages(t *testing.T) {
	alone := map[string]bool{"Print": true, "Printf": true, "begin": true, "trigger": true, "send": true, "NewReplacer": true, "line": true}
	known := map[string]bool{ // hằng và bảng đã có bản tiếng Anh nằm ngay cạnh
		"Screenshot {năm}-{tháng}-{ngày} {giờ}{phút}{giây}": true, "Tiếng Việt": true,
		"tháng": true, "ngày": true, "giờ": true, "phút": true, "giây": true, "năm": true,
	}
	pairs := 0
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(filepath.ToSlash(path), "/tools/") {
			return err
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		fine := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				name := ""
				switch f := n.Fun.(type) {
				case *ast.Ident:
					name = f.Name
				case *ast.SelectorExpr:
					name = f.Sel.Name
				}
				both := (name == "tr" || name == "Tr" || name == "T" || name == "Err") && len(n.Args) == 2
				if both {
					pairs++
					ast.Inspect(n.Args[1], func(a ast.Node) bool {
						if l, ok := a.(*ast.BasicLit); ok && (vietnamese.MatchString(l.Value) || l.Value == `""`) {
							t.Errorf("%s: bản tiếng Anh là %s", set.Position(l.Pos()), l.Value)
						}
						return true
					})
				}
				if both || alone[name] {
					for _, a := range n.Args {
						ast.Inspect(a, func(a ast.Node) bool { fine[a] = true; return true })
					}
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && !fine[n] && vietnamese.MatchString(n.Value) && !known[strings.Trim(n.Value, `"`)] {
					t.Errorf("%s: %s chưa có bản tiếng Anh", set.Position(n.Pos()), n.Value)
				}
			}
			return true
		})
		return nil
	})
	if err != nil || pairs < 80 {
		t.Fatal(pairs, err)
	}
}
