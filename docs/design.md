# Snip

App chụp màn hình thay Snipping Tool, viết bằng Go, gọi thẳng Win32, không cgo. Nằm sẵn ở khay hệ thống. Hai thứ nặng chạy trong tiến trình phụ: đọc chữ (WebView2) và quay màn hình (Media Foundation).

## Vì sao có app này

Đo trên một laptop Windows 11 (build 26220) dùng hằng ngày, tháng 12/2026:

- Win+Shift+S chỉ là `explorer` mở link `ms-screenclip:///?source=HotKey`, mỗi lần một tiến trình Snipping Tool mới.
- 12 ngày: 61 lần mở, 44 tiến trình không thoát (1,4 GB, gần 33 nghìn handle), 20 lần không ra ảnh (gồm cả lần tự bỏ), 16 lần phải bấm lại trong vòng một phút.
- Máy chạy sát trần bộ nhớ (73,9/77,9 GB), nên thứ gì phải khởi động mới đều chậm.
- 30 ngày: 265 ảnh, không file nào bị sửa lại, không quay video.

## Phạm vi

Có: chụp vùng, cửa sổ, cả màn hình; tự chép vào clipboard; tự lưu vào thư mục Screenshots với đúng kiểu tên của Snipping Tool; vẽ nhanh trong cửa sổ riêng (bút, mũi tên, khung, bôi vàng, che mờ, cắt, chèn chữ, hoàn tác).

Thêm sau: đọc chữ và mã QR, dò vùng bên trong cửa sổ, quay màn hình và xuất GIF, trang cài đặt; mỗi thứ có mục riêng ở dưới.

Không: ghi âm thanh khi quay, cắt ghép video, hẹn giờ.

Hỏng là khi: bấm phím mà không lên; lên mà phải chờ; làm mất ảnh hay bản quay.

## Cách làm đã chọn

| Cách | Được | Mất |
|---|---|---|
| **Go (chọn)** | Có sẵn toolchain; nhẹ; gọi thẳng Win32 được mà không cần cgo | RAM khoảng chục MB, hơn Rust vài MB |
| Rust | Nhẹ nhất | Phải cài thêm toolchain, mà không nhanh hơn vì thời gian nằm ở Windows |

## Bấm phím tới lúc chọn được vùng

Chụp cả hai màn hình mất 45-80 ms, còn đưa một lớp phủ lên hình chỉ 10-20 ms. Nên:

1. **Lớp tối** (cửa sổ đen, độ đục 50%, tạo sẵn) hiện ngay, được loại khỏi ảnh chụp bằng `WDA_EXCLUDEFROMCAPTURE`. Nếu Windows từ chối loại nó ra thì chụp trước rồi mới hiện.
2. Lớp tối lên hình rồi mới chụp: chụp song song làm lớp tối lên chậm hẳn (60 ms).
3. **Cửa sổ ảnh đứng yên** thay vào, vẽ ảnh vừa chụp tối đúng 50% nên mắt không thấy chuyển. Cửa sổ này không bị loại khỏi ảnh chụp, để người dùng qua Parsec vẫn nhìn thấy.

Kéo là chọn vùng. Bấm một cái là lấy vùng đang được viền (xem mục dưới). Enter lấy cả màn hình đang trỏ. Esc hoặc chuột phải là bỏ. Bấm Win+Shift+S lần nữa thì làm lại từ đầu, nên không bao giờ kẹt. Esc và Enter đăng ký bằng `RegisterHotKey` trong lúc chọn, không phụ thuộc cửa sổ nào đang có focus.

Số đo trên màn hình thật (`bench_test.go`, 15 lần, máy vừa khởi động lại, còn trống khoảng 10 GB RAM):

| | Trung vị | Tệ nhất |
|---|---|---|
| Phím vào hệ thống tới lúc hook thấy | dưới 0,1 ms | 0,5 ms |
| Lớp tối lên hình | 12 ms | 22 ms |
| Ảnh đứng yên thay vào | 57 ms | 75 ms |
| Lớp tối, sau khi app bị ép nhả hết RAM | 12 ms | 26 ms |

Chưa đo lúc máy cạn RAM, mà đó mới là lúc Snipping Tool tệ nhất (khi điều tra máy chỉ còn 0,2 GB trống). Muốn biết Snip lúc đó ra sao thì xem `snip.log`.

Từng thử ghim app trong RAM (`SetProcessWorkingSetSizeEx`), nhưng phép ép nhả RAM vẫn lấy đi gần hết (20,6 còn 0,6 MB), nên chưa biết ghim có ích gì không. Đã bỏ, không theo tiếp.

Tắt bộ gõ cho cả tiến trình (`ImmDisableIME`): để bật thì mỗi lần đổi focus có lúc đứng tới 2 giây.

## Dò vùng bên trong cửa sổ

Ban đầu bấm một cái chỉ lấy được cả cửa sổ. Phần này thêm ngày 31/12/2026.

| Cách | Được | Mất |
|---|---|---|
| **Nhìn điểm ảnh của ảnh đứng yên (chọn)** | App nào cũng dò được; kết quả luôn khớp với thứ đang thấy; không đụng tới app khác | Đoán theo hình nên có lúc sai; hai khối không có viền mà cũng không cách nhau thì không tách được |
| Hỏi app qua UI Automation | Biết đúng từng phần tử | Edge, VS Code, Claude chạy trên Chromium: PixPin phải bắt người dùng mở trình duyệt với `--force-renderer-accessibility`, Snipaste không thấy được bên trong trang web. Câu trả lời là của màn hình lúc hỏi chứ không phải của ảnh đứng yên |
| Cửa sổ con, như ShareX | Rẻ nhất | Trong chín app hay dùng đem thử chỉ Explorer và Studio 3T có cửa sổ con |

**Chọn vùng nào:** vùng nhỏ nhất chứa con trỏ mà rộng từ 200 và cao từ 80 điểm (98% trong 3.199 ảnh chụp thật của một người dùng rộng hơn 280 và cao hơn 96). Lăn chuột để ra vùng ngoài, hết cỡ là cả cửa sổ, hoặc vào vùng trong, kể cả vùng nhỏ như nút, ô nhập. Vùng đã lăn tới được giữ cho tới khi con trỏ ra khỏi nó. Trỏ vào 32 điểm trên cùng của cửa sổ thì lấy cả cửa sổ, để việc hay làm nhất trước đây vẫn chỉ là một lần bấm.

**Cách dò** ghi ở đầu [zone.go](../internal/zone/zone.go). Dò ngay trên luồng giao diện, mỗi cửa sổ một lần, lúc con trỏ vào nó: cửa sổ thật mất 1-15 ms, trường hợp cố tình làm nặng ở 1920×1080 mất khoảng 20 ms. Làm ở luồng nền thì phải lo ảnh bị đóng giữa chừng, mà đọc vùng nhớ của ảnh đã đóng là sập cả app.

**Đo** bằng `tools/zones/shoot.mjs` và `internal/zone/eval_test.go`: chụp trang công khai bằng Edge ẩn, sáng và tối, lấy toạ độ phần tử làm đáp án. Bảng dưới chỉ tính phần tử nhìn thấy rõ cả bốn cạnh, đúng loại mà bộ dò đi tìm. Nó cho biết khung rõ ràng có bị bỏ sót không, chứ không phải độ đúng nói chung.

| | Khung thật | Trỏ vào là chọn sẵn | Tới được, tính cả lăn chuột |
|---|---|---|---|
| 19 trang dùng để chỉnh hằng số | 225 | 72% | 81% |
| 9 trang khác | 100 | 71% | 77% |

Tập 9 trang không dùng để chỉnh hằng số, nhưng luật về ô lưới biểu đồ thì rút ra từ nó. Phần hụt chủ yếu là dải đầu trang ghép từ vài dòng, và khung chính bị bóng đổ của thanh bên lấn mất vài điểm.

Trỏ bừa một điểm trên trang thì 15-21% không ra vùng nào, tức lấy cả cửa sổ. Phần còn lại có 56% trùng đúng một phần tử của trang; số kia là cụm ghép từ vài phần tử, như tiêu đề kèm đoạn văn hay một hàng thẻ, hoặc là sai.

Với cửa sổ thật (Telegram, Claude, Edge, Outlook, VS Code, RustDesk, Windows Terminal, Studio 3T) mới xem bằng mắt trên sơ đồ khung, chưa có số.

**Trần đã biết:** bảng kẻ ô có chữ sát vạch kẻ, như Excel, chỉ ra cả bảng chứ không tới được từng dòng, từng ô, vì chữ dính vào lưới thành một đám. Các hằng số tính theo điểm ảnh, chưa nhân theo tỉ lệ màn hình.

Các hằng số đều đã thử lệch đi: `alike` 0 còn 77%, 4 còn 75%; `long` 6 còn 80%, 12 còn 77%; `gap` 20 còn 79%; `panel` từ 20 tới 70 gần như không đổi.

## Giành Win+Shift+S

- **Đường chính:** hook bàn phím mức thấp trên luồng riêng. Chỉ so với các tổ hợp đã đặt, không ghi lại phím nào. Cài lại mỗi phút vì Windows lặng lẽ gỡ hook nào từng trả lời chậm.
- **Đường phụ cho phím không phải của Windows** (`Win+Shift+X`, phím tự chọn): đăng ký thêm bằng `RegisterHotKey`, để lúc hook vừa bị gỡ mà chưa cài lại thì phím vẫn lên. Hook nuốt phím trước nên bình thường đường này không chạy; nhật ký ghi `phím nóng` là nó vừa cứu một lần. App treo thì phím loại này không gọi được bản mới ra dọn, phải bấm `Win+Shift+S`.
- **Đường dự phòng cho phím của Windows:** đứng tên nhận link `ms-screenclip`. Hook không thấy phím (cửa sổ quyền admin đang ở trước, app bị tắt) thì `explorer` mở `snip.exe` với link đó; tiến trình mới báo cho app đang chạy rồi thoát, hoặc tự thành app chính. Windows bắt người dùng tự chọn app mặc định trong Settings, app không tự đổi được.
- Mở một bản build khác khi Snip đang chạy thì bản đang chạy nhường chỗ (`wmLeave`), phân biệt bằng giờ sửa của file exe. Thiếu cái này thì bản mới âm thầm nhờ bản cũ rồi thoát, người dùng tưởng đã lên bản mới: đã xảy ra thật.
- App bị treo thì hook để phím đi tiếp cho `explorer`; Snip mới được mở ra sẽ kết thúc cái cũ rồi thay chỗ.
- Link có `type=textExtractor` (Win+Shift+T) thì mở chế độ đọc chữ. Link có `type=recording` (Win+Shift+R) thì mở chế độ quay. Dạng gọi từ app khác, có chờ kết quả trả về, thì chuyển lại cho Snipping Tool.

## Sau khi chọn

Việc này chạy trên luồng riêng: app khác treo mà đang giữ clipboard thì Windows bắt chờ vài giây, và lúc đó lớp phủ vẫn phải lên được. Ảnh vào clipboard dạng PNG và DIB (độ đục luôn là 255, để dán vào app Chromium không bị trong suốt), rồi ghi file. Trùng tên thì thêm ` (1)`, không bao giờ ghi đè. Ảnh thu nhỏ hiện ở góc dưới phải vài giây; bấm vào thì mở cửa sổ vẽ.

Cửa sổ vẽ: Enter là xong (chép, lưu thành file mới, đóng). Bản gốc luôn còn. Che mờ thay vùng đó bằng các ô màu lấy ngẫu nhiên từ chính nó, nên không dò ngược lại được nội dung như làm mờ hay làm vỡ ô thông thường.

Mũi tên và khung có bảng chọn kiểu ngay dưới nút (`style.go`): đầu mũi tên, hay hình chữ nhật, bo góc, elip; nét liền, đứt, chấm; ba độ dày. Mỗi công cụ nhớ kiểu riêng tới khi thoát app. Mẫu trong bảng vẽ bằng đúng mã vẽ lên ảnh. Giữ Shift thì ra hình vuông, hình tròn, hay mũi tên thẳng góc.

Chèn chữ (`typing.go`): bấm vào ảnh là gõ, chữ hiện thẳng trên ảnh vì app tự vẽ. Việc gõ thì nhờ một ô `EDIT` của Windows nằm khuất ngoài mép cửa sổ, nên con trỏ, bôi chọn, dán và UniKey đều có sẵn. Bấm ra ngoài hoặc Esc là chốt chữ, không bỏ; muốn bỏ thì Ctrl+Z. Đã chốt thì không sửa lại nội dung được nữa. Nền chữ có ba kiểu, đổi bằng nút trên thanh hoặc Ctrl+B: không nền; nền màu đang chọn với chữ trắng hoặc đen, bên nào dễ đọc hơn; chữ màu trên nền trắng hoặc đen. Bộ gõ có sẵn của Windows không dùng được ở đây, vì app chính tắt bộ gõ cho cả tiến trình; UniKey chạy bằng hook nên không bị.

## Đọc chữ và mã QR

`Win+Shift+X` mở cùng lớp phủ đó, viền vàng và con trỏ chữ I. Chọn X vì T xa tay trái, còn X nằm ngay dưới S và đang trống. D gần hơn nhưng PowerToys Mouse Jump dùng rồi. `Win+Shift+T` vẫn nhận chừng nào chưa đổi phím đọc chữ, để Snipping Tool khỏi nhảy ra. Chọn xong thì chữ vào clipboard, không chép và không lưu ảnh. Ảnh đã chụp rồi thì bấm nửa phải của ảnh thu nhỏ. Nội dung đọc được hiện ở góc màn hình để thấy ngay có đọc nhầm không.

**Mã QR** đọc bằng gozxing ngay trong app, trước khi đọc chữ. Có mã thì lấy nội dung mã. Người ta hay kéo sát hoặc lẹm vào mã, nên `ocr.QR` nhìn rộng ra ngoài vùng chọn một chút và chỉ lấy mã có tâm nằm trong vùng; nó cũng tự thêm lề trắng và phóng to khi mã nhỏ. Đo trên các mã có trong 3.247 ảnh chụp thật: đọc được 45/46 ảnh (OpenCV 44); kéo sát mép 39/40 (trước khi sửa 35), thu còn một nửa 35/40 (trước 25). Chỉ link web mới bấm mở được, và không bao giờ tự mở.

**Chữ** đọc bằng Tesseract. Bộ đọc có sẵn của Windows nhanh hơn nhiều nhưng không có tiếng Việt: đọc thử sai 82% số từ. Hai mô hình tiếng Việt và tiếng Anh đọc cùng một ảnh song song, rồi `ocr/text.go` ghép lại: mỗi hàng lấy bản đáng tin hơn, riêng chữ số lấy bản tiếng Anh, vì mô hình tiếng Việt đọc số 0 gạch chéo của Consolas thành 9. Chữ được gom theo hàng ngang từ toạ độ từng từ, vì gặp code hay bảng thì Tesseract xáo thứ tự các hàng. Tesseract cần WebView2, thứ vừa nặng vừa có thể treo, nên nó không nằm trong app chính:

- Lúc cần đọc, app mở thêm một `snip.exe --read`. Mọi thứ của WebView2 nằm trong tiến trình phụ đó; nó sập thì phần chụp không hề gì, và lần đọc sau tự mở lại.
- Mở ngay khi bấm phím đọc chữ, để nạp xong trong lúc người dùng còn đang chọn. Với ảnh thu nhỏ thì chờ tới lúc bấm: trỏ chuột ngang qua góc màn hình mà đã mở 7 tiến trình thì quá tay.
- Hai phút không dùng thì tắt. Tiến trình phụ và mọi tiến trình WebView2 của nó nằm trong một job của Windows, đóng job là chết hết, kể cả khi Snip bị giết. Để WebView2 tự thoát thì nó còn nằm lại hơn 5 giây.
- Trang trong WebView2 không ra mạng được: mọi yêu cầu đều do `webview.go` trả lời từ file nhúng trong exe, thứ gì không có thì trả 404.

Đo ngày 30/12/2026, chữ dựng bằng GDI, 8 font, 12-18 px: tiếng Việt sai 3,8% số từ (riêng Cascadia Mono khoảng 13%). Ba dòng chữ mất 0,2-0,35 giây, 2.400 ký tự mất 2,9 giây, lần đầu cộng thêm khoảng 1,5 giây để mở bộ đọc. Lúc bộ đọc đang mở tốn khoảng 290 MB RAM.

Bẫy: `corePath`, `workerPath`, `langPath` trong `internal/ocr/web/ocr.js` thiếu cái nào là Tesseract.js tự lên CDN tải cái đó.

## Quay màn hình và GIF

`Win+Shift+R` mở cùng lớp phủ đó, viền đỏ. Chọn xong là quay luôn, không đếm ngược. Viền quanh vùng quay và thanh dừng được loại khỏi video bằng `WDA_EXCLUDEFROMCAPTURE`, như lớp tối. Đã thử trên màn hình thật: đặt một cửa sổ mang cờ đó vào vùng đang quay thì hình lấy về không đổi điểm nào, bỏ cờ đi thì đổi 100%.

**Tiến trình phụ.** Bộ mã hoá của card hình để lại khoảng 65 MB trong tiến trình cho tới khi thoát, và trình điều khiển có lỗi thì kéo sập cả tiến trình. Nên việc quay, xuất GIF nằm trong `snip.exe --film` (`film.go`), xong việc là thoát. Nó được mở ngay khi bấm phím, vì nạp bộ mã hoá lần đầu mất 0,6-0,7 giây, vừa bằng lúc người dùng chọn vùng. App chính báo dừng bằng cách đóng đường gửi lệnh; app chính có chết thì đường đó cũng đứt, nên bản quay vẫn được lưu trọn.

**Lấy hình.** Đo ngày 31/12/2026, một khung 1920×1080:

| | Màn hình laptop (card AMD) | Màn hình ngoài (card NVIDIA) |
|---|---|---|
| **Desktop Duplication (chọn)** | 2,5 ms | 9 ms |
| GDI | 20,5 ms | |

Desktop Duplication còn cho biết khi nào màn hình không đổi. GDI giữ làm đường lùi, cho màn hình xoay dọc hay khi Windows từ chối. Windows.Graphics.Capture chưa thử: phải qua WinRT, và mặc định Windows vẽ thêm viền vàng quanh màn hình. Cả hai cách đang dùng đều không có con trỏ chuột nên `film.go` tự vẽ vào.

**Mã hoá** H.264 bằng Media Foundation, ưu tiên bộ mã hoá của card hình. Gói `video` tự đổi màu sang NV12, chỉ những hàng có thay đổi: để Media Foundation đổi thì tốn hơn 20 ms CPU mỗi khung, và nó tự chèn thêm khung. Quay thật cả màn hình 1920×1080 đạt 29 khung/giây trên cả hai màn hình (đích là 30), khoảng cách giữa hai khung lớn nhất 41 ms, tốn 16-32% một nhân khi màn hình ít đổi. Khung nào cũng đổi hết, như xem phim, thì vẫn 29 khung/giây và tốn 37-45% một nhân. Máy bận tới mức lỡ nhịp thì lấy hình ngay khi rảnh, nên chậm bao nhiêu giảm bấy nhiêu khung chứ không tụt còn một nửa. Khung thứ hai tới sau 0,2 giây, còn khung đầu đứng yên trong lúc đó. Chụp ảnh giữa lúc đang quay cả màn hình thì lớp phủ lên sau 18 ms thay vì 14,5 ms.

**Không mất bản quay.** Lúc quay, video ghi thẳng vào `%LOCALAPPDATA%\snip\quay` dạng MP4 rời khúc, đọc được cả khi đứt giữa chừng: giết tiến trình sau 600 khung thì cứu được 594; giết trong nửa giây đầu thì chưa có gì để cứu. Quay xong mới chép sang MP4 thường trong `Videos\Screen Recordings`, không mã hoá lại. Chưa chép được (Defender chặn, đĩa đầy) thì bản kia nằm nguyên, lần mở Snip sau tự thử lại.

**GIF** ghi thẳng ra file từng khung (`anim`): chỉ phần khác khung trước, bảng màu riêng cho mỗi khung, lệch dưới 6 mức màu thì coi như không đổi để nhiễu do nén video không sinh khung mới. Bản quay 15 giây cỡ 1484×908 xuất mất 4-5 giây; thao tác bình thường ra khoảng 0,3 MB, cuộn trang liên tục ra 14 MB. Vì vậy mới giới hạn 960 điểm, 12 khung/giây, một phút.

Bẫy: thuộc tính "đưa mục lục lên đầu file" của Media Foundation (`MF_MPEG4SINK_MOOV_BEFORE_MDAT`) làm hỏng dữ liệu khi chép H.264 không mã hoá lại. Bộ mã hoá phần mềm mặc định dùng khung B, làm cả phim lệch đi vài khung.

## Cài đặt

Mở từ menu ở khay hệ thống. Lựa chọn nằm trong `HKCU\Software\Snip`; app đọc thẳng registry đúng lúc cần, không giữ bản sao, nên đổi gì có hiệu lực ngay. Chỉ phím tắt là có bản sao trong bộ nhớ, vì hook xét nó ở mọi lần bấm phím trong máy; đổi phím thì trang cài đặt báo app chính nạp lại.

Trang này là một tiến trình riêng, `snip.exe --settings`, vì hai lẽ:

- App chính tắt bộ gõ của Windows cho cả tiến trình để khỏi khựng lúc đổi focus, và đã tắt thì không bật lại được. Ô mẫu tên file cần gõ tiếng Việt, nên phải nằm ở tiến trình khác. UniKey chạy bằng hook nên không phụ thuộc chuyện này; bộ gõ có sẵn của Windows thì có.
- Trang cài đặt có hỏng cũng không làm mất phím chụp.

Ô mẫu tên là `EDIT` thật của Windows, mọi thứ còn lại tự vẽ cho cùng kiểu với cửa sổ vẽ. Trang không cuộn được, nên màn hình thấp quá thì thu nhỏ cả trang cho vừa. Đổi giao diện hay phím tắt thì trang này nhắn sang app chính bằng thông điệp riêng `wmChanged`; mượn `WM_SETTINGCHANGE` không được vì Windows cấm `PostMessage` thông điệp đó.

**Phím tắt.** Mỗi việc một tổ hợp, lưu thành chữ như `Ctrl+Alt+Z`; giá trị hỏng thì coi như chưa đổi. Đổi hay tắt phím nào thì phím cũ trả lại cho Windows.

- Lúc chờ phím mới, trang này tự cài một hook bàn phím riêng: tổ hợp mà Windows hay app khác đang giữ không bao giờ tới được cửa sổ. Hook gỡ ngay khi xong, bấm Esc, bấm chỗ khác hay sang cửa sổ khác.
- Hook của app chính cũng thấy phím đó và sẽ mở lớp phủ. Nên trong lúc chờ, trang này để một dấu trên cửa sổ của mình, app chính thấy cửa sổ đang ở trước có dấu đó thì để phím đi qua. Nhắn "tạm dừng" rồi "nghe lại" thì gọn hơn, nhưng trang cài đặt chết giữa chừng là mất luôn phím chụp.
- Nhả phím ra mới tính là xong. Nhận ngay lúc nhấn thì app chính thấy phím đó lặp lại và chụp luôn.
- Chữ, số, dấu câu phải có `Win`, `Alt` hoặc `Ctrl+Shift` đi kèm, kẻo cả máy không gõ hay chép dán được. `Win+L`, `Ctrl+Alt+Delete` thì hook không chặn được; `Alt+F4` thì không nên chặn.
- Phím nào `RegisterHotKey` nói đã có nơi giữ thì vẫn nhận, kèm một lời nhắc. Không nhắc không có nghĩa là trống: app bắt phím bằng hook, như PowerToys Mouse Jump, thì không hỏi được.

**Tên file.** Xem trước và lúc chụp dùng chung hàm `fileName`. Mẫu có hiệu lực ngay cả khi còn gõ dở, nên mẫu nào cũng phải ra một cái tên ghi được: ký tự cấm đổi thành `-`, dài quá thì cắt, trống thì về mẫu mặc định, tên dành riêng như `NUL` thì thêm `_` trên bản Windows nào còn cấm.

**Không mất ảnh.** Chọn thư mục mới thì ghi thử trước khi nhận. Lúc chụp mà thư mục đó không nhận được, hay không trả lời trong 5 giây, thì ảnh sang Screenshots và có thông báo. Mỗi ảnh lưu trong một goroutine riêng, để ổ mạng treo không làm ảnh sau chậm vào clipboard. Đang tắt tự lưu mà clipboard cũng hỏng thì ảnh vẫn được lưu thành file, vì không còn bản nào khác.

## Quyết định nhỏ (của người viết)

- Không có chữ trên lớp phủ, ảnh thu nhỏ và thanh công cụ; giải thích nằm ở tooltip.
- Tiếng Việt và tiếng Anh. Hai bản của một câu viết cạnh nhau tại chỗ dùng, `tr("Chụp", "Capture")`, không có bảng dịch riêng; thiếu bản tiếng Anh thì `internal/lang` báo lỗi test. Chưa chọn thì dùng tiếng Việt khi Windows hiện tiếng Việt hoặc định dạng vùng là Việt Nam. Nhật ký luôn bằng tiếng Việt. Cửa sổ vẽ đang mở giữ ngôn ngữ cũ tới khi mở lại.
- Giao diện sáng hay tối theo Windows, hoặc theo lựa chọn trong trang cài đặt (`theme.go`). Mọi cặp chữ và nền có test độ tương phản theo WCAG. Lớp phủ không có giao diện: nó chỉ làm tối thứ đang có trên màn hình.
- Nhật ký ở `%LOCALAPPDATA%\snip\snip.log` ghi mỗi lần chụp đi đường nào và mất bao nhiêu mili giây, để lần sau thấy chậm thì có số mà xem.

## Chưa thử trên máy thật

Test chạy trên desktop ẩn, với màn hình, clipboard và registry giả, nên những thứ sau chưa ai xác nhận:

- Đứng tên app mặc định rồi thoát Snip, bấm phím thì Windows có mở lại nó không. Chưa có gì chứng minh Windows 11 build 26220 tôn trọng lựa chọn này.
- Quay màn hình: cả lượt từ lúc bấm phím tới lúc dán video ra app khác, khoá máy hay đổi độ phân giải giữa chừng, màn hình rộng quá 4096 điểm.
- Bấm phím khi cửa sổ quyền admin, menu hay Start đang mở.
- Gõ tiếng Việt bằng UniKey vào chữ trên ảnh.
- Trong trang cài đặt: gõ tiếng Việt vào ô mẫu tên, thư mục bị Defender chặn, ổ mạng thật.
- Đổi phím tắt bằng bàn phím thật (mới thử bằng phím giả `F24`): tổ hợp có `Alt`, tranh phím với UniKey hay PowerToys, phím tự chọn khi cửa sổ quyền admin đang ở trước.
- Màn hình có tỉ lệ khác 100%. Bộ dò vùng nhiều khả năng phải chỉnh lại từ 150% trở đi.
- Windows 10.
