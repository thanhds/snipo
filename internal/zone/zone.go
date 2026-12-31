// Package zone tìm các vùng chữ nhật có nghĩa trong ảnh một cửa sổ: khung, thẻ, hộp thoại, ảnh, khối nội dung. Chỉ nhìn điểm
// ảnh, không hỏi gì app đang vẽ ra nó, nên app nào cũng dò được và kết quả luôn khớp với thứ đang thấy.
//
// Giao diện gần như luôn là các mảng màu phẳng đặt cạnh hay chồng lên nhau, và ảnh chụp màn hình giữ đúng màu từng điểm. Vì vậy:
//
//  1. Mỗi hàng được cắt thành đoạn phẳng (đủ dài, một màu) và đoạn nét (mọi thứ còn lại: chữ, viền, hoạ tiết).
//  2. Đoạn phẳng cùng màu chạm nhau gộp thành mảng, đoạn nét chạm nhau gộp thành đám.
//  3. Mảng hay đám nào lấp gần kín bốn cạnh khung bao của nó thì khung bao đó là một vùng.
//  4. Các vùng thẳng hàng, sát nhau ghép thành vùng lớn hơn: dòng thành bảng, đầu và thân thành thẻ.
//  5. Trong mỗi mảng lớn, thứ nằm trên nó được chia theo khoảng trống để ra các khối không có viền.
package zone

import (
	"cmp"
	"image"
	"slices"

	"snip/internal/draw"
)

const (
	alike = 2   // hai màu lệch mỗi kênh không quá chừng này thì coi là một, để bóng đổ và nền chuyển màu nhẹ không vỡ vụn
	long  = 8   // đoạn phẳng ngắn hơn chừng này là khe giữa các chữ, tính luôn là nét
	full  = 0.6 // phần của cạnh phải được lấp để tính là có cạnh; góc bo và thứ nằm đè làm hụt phần còn lại
	gap   = 14  // khoảng trống từ chừng này mới tách khối; khe giữa hai dòng chữ hẹp hơn
	panel = 40  // mảng chiếm từ chừng này phần trăm cửa sổ mới chia thứ nằm trên nó thành khối; nhỏ hơn thì tự nó là một khối
	slack = 4   // hai vùng lệch nhau không quá chừng này thì là một

	minW, minH = 40, 20 // nhỏ hơn thì bỏ
)

type run struct {
	x0, x1 int32
	up     int32 // đoạn đại diện của mảng hay đám chứa nó
	color  uint32
	flat   bool
}

type finder struct {
	runs []run
	rows []int32 // đoạn đầu tiên của mỗi hàng; thêm một phần tử cuối
}

func same(a, b uint32) bool {
	if a == b {
		return true
	}
	for s := 0; s < 24; s += 8 {
		if d := int(a>>s&255) - int(b>>s&255); d > alike || d < -alike {
			return false
		}
	}
	return true
}

// scan cắt phần r của ảnh thành các đoạn.
func (f *finder) scan(m *draw.Image, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		f.rows = append(f.rows, int32(len(f.runs)))
		row, first := m.Pix[y*m.W+r.Min.X:][:r.Dx()], len(f.runs)
		for x := 0; x < len(row); {
			from, c := x, row[x]
			for x++; x < len(row) && same(row[x], c); x++ {
			}
			flat := x-from >= long
			if n := len(f.runs); !flat && n > first && !f.runs[n-1].flat {
				f.runs[n-1].x1 = int32(x)
			} else {
				f.runs = append(f.runs, run{int32(from), int32(x), int32(n), c, flat})
			}
		}
	}
	f.rows = append(f.rows, int32(len(f.runs)))
}

func (f *finder) root(i int32) int32 {
	for f.runs[i].up != i {
		f.runs[i].up = f.runs[f.runs[i].up].up
		i = f.runs[i].up
	}
	return i
}

// join gộp hai đoạn chạm nhau (kể cả chạm góc) nếu link cho phép.
func (f *finder) join(link func(a, b *run) bool) {
	union := func(i, j int32) {
		if link(&f.runs[i], &f.runs[j]) {
			if a, b := f.root(i), f.root(j); a < b {
				f.runs[b].up = a
			} else {
				f.runs[a].up = b
			}
		}
	}
	for y := range len(f.rows) - 1 {
		for i := f.rows[y] + 1; i < f.rows[y+1]; i++ {
			union(i-1, i)
		}
		if y == 0 {
			continue
		}
		for i, j := f.rows[y-1], f.rows[y]; i < f.rows[y] && j < f.rows[y+1]; {
			a, b := &f.runs[i], &f.runs[j]
			if a.x0 <= b.x1 && b.x0 <= a.x1 {
				union(i, j)
			}
			if a.x1 < b.x1 {
				i++
			} else {
				j++
			}
		}
	}
}

// boxes tính khung bao của từng mảng (flat) hay từng đám, đặt ở vị trí của đoạn đại diện.
func (f *finder) boxes(flat bool) []image.Rectangle {
	out := make([]image.Rectangle, len(f.runs))
	for y := range len(f.rows) - 1 {
		for i := f.rows[y]; i < f.rows[y+1]; i++ {
			if a := &f.runs[i]; a.flat == flat {
				k := f.root(i)
				out[k] = out[k].Union(image.Rect(int(a.x0), y, int(a.x1), y+1))
			}
		}
	}
	return out
}

// framed: đám k chạm đủ dài vào cả bốn cạnh khung bao của nó. Viền và ảnh thì có, chữ thì không. Cạnh nào nằm ngay mép cửa sổ
// thì cho qua: khung cuộn dở bị mép cửa sổ cắt ngang vẫn là khung.
func (f *finder) framed(k int32, box image.Rectangle, size image.Point) bool {
	var top, bottom, left, right int
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for i := f.rows[y]; i < f.rows[y+1]; i++ {
			a := &f.runs[i]
			if a.flat || f.root(i) != k {
				continue
			}
			if y == box.Min.Y {
				top += int(a.x1 - a.x0)
			}
			if y == box.Max.Y-1 {
				bottom += int(a.x1 - a.x0)
			}
			if int(a.x0) == box.Min.X {
				left++
			}
			if int(a.x1) == box.Max.X {
				right++
			}
		}
	}
	held := func(n, side int, edge bool) bool { return edge || float64(n) >= full*float64(side) }
	return held(top, box.Dx(), box.Min.Y == 0) && held(bottom, box.Dx(), box.Max.Y == size.Y) &&
		held(left, box.Dy(), box.Min.X == 0) && held(right, box.Dy(), box.Max.X == size.X)
}

// trim bỏ dần các hàng, các cột ngoài rìa của box mà mảng k trải chưa tới phần full. Nhờ vậy khung soạn thảo dính liền với thẻ
// đang mở phía trên vẫn ra đúng khung soạn thảo, còn hộp thông báo nằm đè ở một góc thì không làm hụt cả khung bên dưới.
// rowsFirst quyết định cắt hàng hay cột trước: mảng hình chữ L có hai đáp án.
func (f *finder) trim(k int32, box image.Rectangle, rowsFirst bool) image.Rectangle {
	mine := func(y int, at func(x0, x1 int)) { // các đoạn của k trên hàng y, phần nằm trong box
		for i := f.rows[y]; i < f.rows[y+1]; i++ {
			if a := &f.runs[i]; a.flat && int(a.x0) < box.Max.X && int(a.x1) > box.Min.X && f.root(i) == k {
				at(max(int(a.x0), box.Min.X), min(int(a.x1), box.Max.X))
			}
		}
	}
	for turn := range 4 {
		if (turn%2 == 0) == rowsFirst {
			ok := func(y int) bool {
				lo, hi := box.Max.X, box.Min.X
				mine(y, func(x0, x1 int) { lo, hi = min(lo, x0), max(hi, x1) })
				return float64(hi-lo) >= full*float64(box.Dx())
			}
			for ; !box.Empty() && !ok(box.Min.Y); box.Min.Y++ {
			}
			for ; !box.Empty() && !ok(box.Max.Y-1); box.Max.Y-- {
			}
		} else {
			// Mỗi cột: k bắt đầu ở hàng nào, tính từ y theo hướng step.
			first := func(y, step int) []int {
				out, left := make([]int, box.Dx()), box.Dx()
				for i := range out {
					out[i] = -1
				}
				for ; left > 0 && y >= box.Min.Y && y < box.Max.Y; y += step {
					mine(y, func(x0, x1 int) {
						for x := x0 - box.Min.X; x < x1-box.Min.X; x++ {
							if out[x] < 0 {
								out[x] = y
								left--
							}
						}
					})
				}
				return out
			}
			top, bottom := first(box.Min.Y, 1), first(box.Max.Y-1, -1)
			ok := func(x int) bool { return top[x] >= 0 && float64(bottom[x]+1-top[x]) >= full*float64(box.Dy()) }
			lo, hi := 0, box.Dx()
			for ; lo < hi && !ok(lo); lo++ {
			}
			for ; hi > lo && !ok(hi-1); hi-- {
			}
			box.Min.X, box.Max.X = box.Min.X+lo, box.Min.X+hi
		}
		if box.Empty() {
			return image.Rectangle{}
		}
	}
	return box
}

func big(r image.Rectangle) bool { return r.Dx() >= minW && r.Dy() >= minH }

func near(a, b image.Rectangle) bool {
	d := func(v int) bool { return v <= slack && v >= -slack }
	return d(a.Min.X-b.Min.X) && d(a.Min.Y-b.Min.Y) && d(a.Max.X-b.Max.X) && d(a.Max.Y-b.Max.Y)
}

func area(r image.Rectangle) int { return r.Dx() * r.Dy() }

// split chia list ở những khoảng trống rộng nhất, theo chiều có khoảng trống rộng hơn, rồi chia tiếp từng phần. Mỗi phần đủ lớn
// là một khối. Khe rộng cắt trước nên tiêu đề còn đi cùng đoạn văn của nó trước khi hai thứ bị tách ra.
func split(list []image.Rectangle, add func(b image.Rectangle, part []image.Rectangle)) {
	across := gaps(list, true, nil) > gaps(list, false, nil)
	widest := gaps(list, across, nil)
	if widest < gap {
		return
	}
	from := 0
	cut := func(i, g int) {
		if g < max(gap, widest*2/3) {
			return
		}
		part := slices.Clone(list[from:i])
		from = i
		var b image.Rectangle
		for _, r := range part {
			b = b.Union(r)
		}
		if big(b) {
			add(b, part)
			split(part, add)
		}
	}
	gaps(list, across, cut)
	cut(len(list), widest)
}

// gaps xếp list theo một trục rồi gọi at(i, g) mỗi khi trước list[i] có khoảng trống g. Trả khoảng trống rộng nhất.
func gaps(list []image.Rectangle, across bool, at func(i, g int)) (widest int) {
	span := func(r image.Rectangle) (int, int) {
		if across {
			return r.Min.X, r.Max.X
		}
		return r.Min.Y, r.Max.Y
	}
	slices.SortFunc(list, func(a, b image.Rectangle) int {
		p, _ := span(a)
		q, _ := span(b)
		return cmp.Compare(p, q)
	})
	_, end := span(list[0])
	for i, r := range list {
		lo, hi := span(r)
		if g := lo - end; g > 0 {
			widest = max(widest, g)
			if at != nil {
				at(i, g)
			}
		}
		end = max(end, hi)
	}
	return
}

// solid: các thứ trong part lấp gần kín bốn cạnh của b, tức b là ảnh hay thẻ chứ không phải khối chữ.
func solid(b image.Rectangle, part []image.Rectangle) bool {
	var top, bottom, left, right int
	for _, r := range part {
		if r.Min.Y <= b.Min.Y+1 {
			top += r.Dx()
		}
		if r.Max.Y >= b.Max.Y-1 {
			bottom += r.Dx()
		}
		if r.Min.X <= b.Min.X+1 {
			left += r.Dy()
		}
		if r.Max.X >= b.Max.X-1 {
			right += r.Dy()
		}
	}
	return min(top, bottom)*5 >= b.Dx()*4 && min(left, right)*5 >= b.Dy()*4
}

// stack ghép các khung thẳng hàng và sát nhau thành một: đầu, thân, chân của một thẻ; các dòng của bảng; logo và menu của thanh
// bên. across là ghép theo chiều ngang.
func stack(list []image.Rectangle, across bool) (out []image.Rectangle) {
	turn := func(r image.Rectangle) image.Rectangle { // đổi trục để chỉ phải viết cho chiều dọc
		if across {
			return image.Rect(r.Min.Y, r.Min.X, r.Max.Y, r.Max.X)
		}
		return r
	}
	boxes := make([]image.Rectangle, len(list))
	for i, r := range list {
		boxes[i] = turn(r)
	}
	slices.SortFunc(boxes, func(a, b image.Rectangle) int { return cmp.Compare(a.Min.Y, b.Min.Y) })
	used := make([]bool, len(boxes))
	for i, all := range boxes {
		n := 1
		for j := i + 1; j < len(boxes) && !used[i]; j++ {
			b := boxes[j]
			if b.Min.Y > all.Max.Y+slack {
				break
			}
			if max(b.Min.X-all.Min.X, all.Min.X-b.Min.X, b.Max.X-all.Max.X, all.Max.X-b.Max.X) <= slack {
				all, used[j] = all.Union(b), true
				n++
			}
		}
		if n > 1 {
			out = append(out, turn(all))
		}
	}
	return
}

// Find trả về các vùng nằm trong phần r của ảnh m, nhỏ trước lớn sau. Vùng trùng với cả r thì không kể.
func Find(m *draw.Image, r image.Rectangle) []image.Rectangle {
	r = r.Intersect(m.Bounds())
	if r.Empty() {
		return nil
	}
	var f finder
	f.scan(m, r)
	f.join(func(a, b *run) bool { return a.flat && b.flat && a.x0 < b.x1 && b.x0 < a.x1 && same(a.color, b.color) })
	flats := f.boxes(true)
	for i := range f.runs { // đường kẻ, viền ngang: là nét chứ không phải mảng
		if a := &f.runs[i]; a.flat {
			b := flats[f.root(int32(i))]
			a.flat = min(b.Dx(), b.Dy()) >= long
		}
	}
	f.join(func(a, b *run) bool { return !a.flat && !b.flat })
	inks := f.boxes(false)

	var marks, things []image.Rectangle // khung bao của mọi đám; của mọi đám và mọi mảng
	for i := range f.runs {
		if f.runs[i].up == int32(i) {
			if f.runs[i].flat {
				things = append(things, flats[i])
			} else {
				marks = append(marks, inks[i])
			}
		}
	}
	things = append(things, marks...)
	on := func(t, g image.Rectangle) bool { return t.In(g) && !near(t, g) } // t nằm trên nền g

	var boxes, grounds []image.Rectangle
	for i := range f.runs {
		k := int32(i)
		if f.runs[i].up != k {
			continue
		}
		if !f.runs[i].flat {
			if big(inks[i]) && f.framed(k, inks[i], r.Size()) {
				boxes = append(boxes, inks[i])
			}
		} else if big(flats[i]) {
			for _, rowsFirst := range [...]bool{true, false} {
				z := f.trim(k, flats[i], rowsFirst)
				if !big(z) || !slices.ContainsFunc(marks, func(t image.Rectangle) bool { return on(t, z) }) {
					continue // nền trống, hay ô lưới của biểu đồ: không ai chụp
				}
				boxes = append(boxes, z)
				if area(z)*100 >= area(r)*panel && !slices.Contains(grounds, z) {
					grounds = append(grounds, z)
				}
				if area(z)*100 >= area(flats[i])*80 { // khung soạn thảo kèm cả dải thẻ
					boxes = append(boxes, flats[i])
				}
			}
		}
	}

	zones := []image.Rectangle{{Max: r.Size()}}
	add := func(list []image.Rectangle, share float64) (added int) { // bỏ vùng gần trùng với vùng đã có
		slices.SortStableFunc(list, func(a, b image.Rectangle) int { return cmp.Compare(area(b), area(a)) }) // cái lớn có cả viền
		for _, z := range list {
			if big(z) && !slices.ContainsFunc(zones, func(o image.Rectangle) bool {
				common := area(z.Intersect(o))
				return near(z, o) || float64(common) >= share*float64(area(z)+area(o)-common)
			}) {
				zones = append(zones, z)
				added++
			}
		}
		return
	}
	add(boxes, 1)
	for add(append(stack(zones[1:], false), stack(zones[1:], true)...), 1) > 0 { // các ô thành dòng, các dòng thành bảng
	}
	for _, g := range grounds {
		list := slices.DeleteFunc(slices.Clone(things), func(t image.Rectangle) bool { return !on(t, g) })
		var blocks []image.Rectangle
		split(list, func(b image.Rectangle, part []image.Rectangle) {
			if !solid(b, part) { // khối chữ thì chừa lề cho dễ nhìn
				b = b.Inset(-gap / 2).Intersect(g)
			}
			blocks = append(blocks, b)
		})
		add(blocks, 0.85)
	}
	zones = zones[1:]
	slices.SortFunc(zones, func(a, b image.Rectangle) int { return cmp.Compare(area(a), area(b)) })
	for i := range zones {
		zones[i] = zones[i].Add(r.Min)
	}
	return zones
}
