// Chạy trong trang WebView2 ẩn mà serve.go mở. Hai worker đọc cùng một ảnh song song, một bằng mô hình tiếng Việt, một bằng mô
// hình tiếng Anh; Go ghép hai kết quả (text.go).
const host = window.chrome.webview;
const workers = Promise.all(["vie", "eng"].map(async (lang) => {
  const w = await Tesseract.createWorker(lang, Tesseract.OEM.LSTM_ONLY, {
    // Ba đường dẫn này bắt buộc phải có: thiếu cái nào là thư viện tự lên CDN tải cái đó.
    workerPath: "/worker.min.js", corePath: "/tesseract-core-simd-lstm.wasm.js", langPath: location.origin,
    workerBlobURL: false, cacheMethod: "none",
  });
  await w.setParameters({ tessedit_pageseg_mode: Tesseract.PSM.AUTO });
  return w;
}));
workers.catch(() => {}); // nạp hỏng thì lần đọc tới sẽ báo

let n = 0;
host.addEventListener("message", async () => {
  const shot = "/shot.png?" + ++n;
  try {
    const [v, e] = await Promise.all((await workers).map((w) => w.recognize(shot, {}, { text: false, tsv: true })));
    host.postMessage(JSON.stringify({ vie: v.data.tsv ?? "", eng: e.data.tsv ?? "" }));
  } catch (err) {
    host.postMessage(JSON.stringify({ err: String(err?.message ?? err) }));
  }
});
host.postMessage("loaded");
