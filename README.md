# Snip

Chụp màn hình thay Snipping Tool: bấm là lên, vì app nằm sẵn chứ không phải khởi động lại mỗi lần. Đọc được chữ (tiếng Việt, tiếng Anh) và mã QR ngay trên máy, quay được màn hình ra MP4 và GIF. Một file exe khoảng 13 MB: [tải về](../../releases/latest).

![Trỏ tới đâu viền vùng đó, lăn chuột đổi cỡ, bấm để chụp, rồi đọc chữ theo vùng](docs/demo.gif)

## Dùng

`Win+Shift+S`, rồi:

| | |
|---|---|
| Kéo chuột | chụp đúng chỗ kéo |
| Bấm một cái | chụp vùng đang có viền: khung, thẻ, bảng, ảnh hay khối chữ dưới con trỏ |
| Lăn chuột | lăn lên thì lấy rộng hơn, hết cỡ là cả cửa sổ; lăn xuống thì lấy hẹp hơn |
| Trỏ vào thanh tiêu đề rồi bấm | chụp cả cửa sổ |
| Enter | chụp cả màn hình đang trỏ |
| Esc, chuột phải | bỏ |

Ảnh vào clipboard và vào thư mục Screenshots. Ảnh thu nhỏ hiện ở góc vài giây, bấm vào nửa trái để vẽ.

`Win+Shift+X`: chọn vùng y như trên, nhưng thứ vào clipboard là chữ trong vùng đó, hoặc nội dung mã QR nếu có. (`Win+Shift+T`, phím đọc chữ sẵn có của Windows, cũng vào đây.) Ảnh vừa chụp cũng đọc được: bấm nửa phải của ảnh thu nhỏ, nửa trái là vẽ. Nhìn lại nội dung hiện ở góc trước khi dùng, nhất là số tiền và số tài khoản: đọc chữ từ ảnh không bao giờ đúng tuyệt đối.

`Win+Shift+R`: chọn vùng y như trên rồi quay luôn. Dừng bằng cách bấm vào thanh nhỏ cạnh vùng quay, hoặc bấm phím đó lần nữa. Video MP4 vào clipboard và thư mục `Videos\Screen Recordings`. Khung nhỏ hiện ra sau đó: bấm nửa trái để xem, nửa phải để xuất GIF; lỡ mất thì vào menu ở khay, mục `Xuất GIF bản quay vừa rồi`. GIF nén kém nên tự thu về tối đa 960 điểm ở cạnh dài, 12 khung mỗi giây, và chỉ lấy một phút đầu. Chưa ghi âm thanh, và mỗi lần chỉ quay được trong một màn hình.

Trong cửa sổ vẽ: `1` bút, `2` mũi tên, `3` khung, `4` bút dạ, `5` che mờ, `6` cắt. `Ctrl+Z`, `Ctrl+Y`. `Enter` là chép, lưu thành file mới rồi đóng; `Ctrl+C` chỉ chép; `Ctrl+S` chỉ lưu. Ảnh gốc không bao giờ bị ghi đè.

## Tuỳ chỉnh

Chuột phải vào biểu tượng ở khay hệ thống, chọn `Cài đặt…`. Đổi gì có hiệu lực ngay.

| | |
|---|---|
| Giao diện | theo Windows, luôn sáng, hoặc luôn tối |
| Tự lưu ảnh | tắt thì ảnh chỉ vào clipboard; trong cửa sổ vẽ vẫn lưu được bằng `Ctrl+S` |
| Nơi lưu | mặc định là thư mục Screenshots của Windows; bản quay thì luôn vào `Videos\Screen Recordings` |
| Tên file | ví dụ `Quầy 1 {ngày}-{tháng} {giờ}h{phút}`; bấm các nút bên dưới ô để chèn ngày giờ, gõ không dấu cũng nhận |
| Ảnh thu nhỏ | ở lại 4 giây, 10 giây, hoặc không hiện |
| Chạy cùng Windows | bật sẵn từ lần mở đầu tiên |
| App chụp mặc định | xem bước 2 của mục [Cài](#cài) |

Trùng tên thì thêm ` (1)`, không bao giờ ghi đè. Nơi lưu không nhận được ảnh (rút ổ, ổ mạng không trả lời, Defender chặn) thì ảnh nằm tạm trong Screenshots và Snip báo cho biết.

## Cài

Cần Windows 11, chưa thử trên bản khác. Phần đọc chữ cần WebView2, Windows 11 có sẵn.

1. Tải `snip.exe` ở [trang Releases](../../releases/latest), để vào một thư mục cố định rồi mở. File chưa có chữ ký số nên lần đầu Windows có thể hiện "Windows protected your PC": bấm `More info`, rồi `Run anyway`. Từ lần đó app tự chạy cùng Windows.
2. Dùng thử thấy ổn rồi thì chuột phải vào biểu tượng ở khay hệ thống, chọn `Cài đặt…`, bấm `Đổi…` ở dòng `App chụp mặc định`, rồi chọn Snip cho `MS-SCREENCLIP`. Bước này để phím vẫn mở Snip cả khi cửa sổ quyền admin đang ở trước, hoặc khi Snip bị tắt. Windows không cho app tự làm bước này.

Sau bước 2, app nào gọi công cụ chụp của Windows rồi chờ lấy ảnh về thì Snip chuyển lại cho Snipping Tool. Phần chuyển này mới thử với app giả, chưa thử với Snipping Tool thật.

**Báo "Defender chặn Snip lưu ảnh":** máy đang bật Controlled folder access, app nào Defender chưa biết đều không ghi được vào Pictures và Videos. Bấm vào thông báo (hoặc mở `windowsdefender://allowappthroughfolder/`), chọn `Add an allowed app`, `Recently blocked apps`, thêm `snip.exe`, rồi thoát và mở lại Snip. Defender nhớ theo đường dẫn, nên bản mới nằm đúng chỗ cũ thì không phải làm lại.

**Gỡ:** tắt `Chạy cùng Windows` trong `Cài đặt…`, chọn `Thoát`, rồi trong Settings chọn lại Snipping Tool cho `MS-SCREENCLIP`.

**Lên bản mới:** chọn `Thoát`, chép đè `snip.exe` cũ rồi mở lại. Để file mới ở chỗ khác rồi mở luôn cũng được: bản đang chạy tự thoát nhường chỗ, trừ khi còn nét vẽ chưa lưu.

Dời thư mục đi chỗ khác thì mở lại `snip.exe` một lần để nó sửa đường dẫn.

## Khi thấy chậm

`%LOCALAPPDATA%\snip\snip.log` ghi từng lần chụp: đi đường nào (`phím`, `link`, `khay`), mấy mili giây thì lớp phủ lên hình, mấy mili giây thì ảnh sẵn sàng, dò ra bao nhiêu vùng trong cửa sổ đang trỏ. Lần đọc chữ thì ghi số ký tự và thời gian, không ghi nội dung. Lần quay thì ghi cỡ và độ dài.

## Build

Cần [Go](https://go.dev/dl/) 1.26 trở lên.

```powershell
go build -trimpath -ldflags "-s -w -H windowsgui" -o bin/snip.exe .
```

Chỉ khi đổi icon hay manifest trong `res/`:

```powershell
go run ./tools/icon
wails3 generate syso -arch amd64 -icon res/icon.ico -manifest res/app.manifest -info res/info.json -out rsrc_windows_amd64.syso
```

Ra bản mới: sửa số phiên bản trong `res/info.json` và `res/app.manifest`, tạo lại file `.syso` bằng lệnh `wails3` ở trên, commit, rồi đẩy một thẻ cùng số:

```powershell
git tag v0.1.1
git push origin main v0.1.1
```

GitHub Actions chạy test, build rồi tự đăng `snip.exe` lên trang Releases.

## Test

`go test ./...` chạy cửa sổ thật trên desktop ẩn, không đụng tới màn hình, clipboard hay thư mục ảnh đang dùng. Đo tốc độ chụp và quay trên màn hình thật (người đang dùng máy không thấy gì):

```powershell
$env:SNIP_BENCH = 1; go test . -run TestReal -v -count=1
```

App nào hay bị dò vùng sai thì chụp cả cửa sổ đó, bỏ ảnh vào một thư mục rồi chạy lệnh dưới. Mỗi ảnh ra thêm một ảnh `map-*.png`, mỗi vùng một màu:

```powershell
$env:ZONES = "D:\duong\dan"; go test ./zone -run Eval -v -count=1
```

Thiết kế và lý do: [docs/design.md](docs/design.md).

## Giấy phép

[MIT](LICENSE). Phần đọc chữ dùng Tesseract.js, mã QR dùng gozxing; giấy phép của mọi phần bên thứ ba nằm trong [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
