// Package lang chọn giữa hai ngôn ngữ của giao diện. Hai bản của một câu luôn viết cạnh nhau ngay tại chỗ dùng, nên không có bảng dịch
// nào để quên cập nhật; nhật ký thì luôn bằng tiếng Việt.
package lang

// English cho biết giao diện đang dùng tiếng Anh. cmd/snip gán hàm đọc lựa chọn của người dùng.
var English = func() bool { return false }

// Text là một câu bằng hai thứ tiếng, dành cho chỗ nào phải giữ nó lại dùng sau.
type Text struct{ vi, en string }

func T(vi, en string) Text { return Text{vi, en} }

func (t Text) String() string {
	if English() {
		return t.en
	}
	return t.vi
}

func Tr(vi, en string) string { return T(vi, en).String() }

type failure struct{ Text }

func (f *failure) Error() string { return f.String() }

// Err là lỗi sẽ hiện cho người dùng. Chữ được chọn lúc hiện, còn bản thân lỗi vẫn so sánh được bằng == và errors.Is.
func Err(vi, en string) error { return &failure{T(vi, en)} }
