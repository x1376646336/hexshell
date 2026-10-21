package sshx

import (
	"bytes"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"hexshell/internal/model"
)

// fakeSource 是内存里的传输来源；failAtOff 之后的 ReadAt 报错，用于模拟读失败。
type fakeSource struct {
	data      []byte
	failAtOff int64
	pos       int64
}

func newFakeSource(size int) *fakeSource {
	data := make([]byte, size)
	rand.New(rand.NewSource(1)).Read(data)
	return &fakeSource{data: data, failAtOff: -1}
}

func (s *fakeSource) Read(p []byte) (int, error) {
	if s.pos >= int64(len(s.data)) {
		return 0, io.EOF
	}
	n := copy(p, s.data[s.pos:])
	s.pos += int64(n)
	return n, nil
}

func (s *fakeSource) ReadAt(p []byte, off int64) (int, error) {
	if s.failAtOff >= 0 && off >= s.failAtOff {
		return 0, errors.New("simulated read failure")
	}
	if off >= int64(len(s.data)) {
		return 0, io.EOF
	}
	n := copy(p, s.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// fakeTarget 是内存里的传输目的地。rejectWriteAt 为 true 时拒绝乱序写入，
// 用来触发 transferThrough 的单流回退。
type fakeTarget struct {
	mu            sync.Mutex
	buf           []byte
	rejectWriteAt bool
	writeAtCalls  int
	writeCalls    int
}

func (t *fakeTarget) WriteAt(p []byte, off int64) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.writeAtCalls++
	if t.rejectWriteAt {
		return 0, errors.New("simulated: server rejects out-of-order writes")
	}
	if end := int(off) + len(p); end > len(t.buf) {
		grown := make([]byte, end)
		copy(grown, t.buf)
		t.buf = grown
	}
	copy(t.buf[off:], p)
	return len(p), nil
}

func (t *fakeTarget) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.writeCalls++
	t.buf = append(t.buf, p...)
	return len(p), nil
}

func (t *fakeTarget) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}

func newProgress(direction string, total int64, events *[]model.TransferProgress) *transferProgress {
	return &transferProgress{
		meta: model.TransferProgress{Direction: direction, Total: total},
		emit: func(e model.TransferProgress) { *events = append(*events, e) },
	}
}

// 分片并行：每个分片恰好写一次，且最终内容与来源一致。
func TestChunkedCopyWritesEveryChunk(t *testing.T) {
	size := 3*chunkSize + 12345 // 大于阈值且非整片
	src := newFakeSource(size)
	dst := &fakeTarget{}
	var events []model.TransferProgress

	if err := chunkedCopy(src, dst, int64(size), newProgress("download", int64(size), &events)); err != nil {
		t.Fatalf("chunkedCopy: %v", err)
	}
	if !bytes.Equal(dst.bytes(), src.data) {
		t.Fatal("分片写入后内容与来源不一致")
	}
	wantChunks := (size + chunkSize - 1) / chunkSize
	if dst.writeAtCalls != wantChunks {
		t.Fatalf("WriteAt 调用 %d 次，应为分片数 %d", dst.writeAtCalls, wantChunks)
	}
	if dst.writeCalls != 0 {
		t.Fatalf("分片路径不应触发单流写入，实际 %d 次", dst.writeCalls)
	}
	if last := events[len(events)-1]; last.Current != int64(size) {
		t.Fatalf("收尾进度 %d，应为总量 %d", last.Current, size)
	}
}

// 服务器拒绝乱序写入时，回退单流重传且数据完整。
func TestTransferThroughFallsBackToSingleStream(t *testing.T) {
	size := 3 * chunkSize
	src := newFakeSource(size)
	dst := &fakeTarget{rejectWriteAt: true}
	fresh := &fakeTarget{}
	resets := 0
	var events []model.TransferProgress

	written, err := transferThrough(dst, src, int64(size), newProgress("upload", int64(size), &events), func() (transferTarget, error) {
		resets++
		return fresh, nil
	})
	if err != nil {
		t.Fatalf("transferThrough: %v", err)
	}
	if written != int64(size) {
		t.Fatalf("写入 %d 字节，应为 %d", written, size)
	}
	if resets != 1 {
		t.Fatalf("reset 调用 %d 次，应为 1", resets)
	}
	if !bytes.Equal(fresh.bytes(), src.data) {
		t.Fatal("回退单流后内容与来源不一致")
	}
	if fresh.writeCalls == 0 {
		t.Fatal("回退后应走单流写入")
	}
	last := events[len(events)-1]
	if last.Current != int64(size) {
		t.Fatalf("回退后进度应收尾到总量：%+v", last)
	}
	// 进度已重置，任何事件都不应超过总量。
	for _, e := range events {
		if e.Current > int64(size) {
			t.Fatalf("回退后进度出现回跳：%+v", e)
		}
	}
}

// 小文件不走分片，也不需要回退。
func TestTransferThroughSmallFileStaysSequential(t *testing.T) {
	size := 64 * 1024 // 小于 minChunkedSize
	src := newFakeSource(size)
	dst := &fakeTarget{rejectWriteAt: true}
	var events []model.TransferProgress

	written, err := transferThrough(dst, src, int64(size), newProgress("download", int64(size), &events), func() (transferTarget, error) {
		t.Fatal("小文件不应触发回退")
		return nil, nil
	})
	if err != nil {
		t.Fatalf("transferThrough: %v", err)
	}
	if written != int64(size) || !bytes.Equal(dst.bytes(), src.data) {
		t.Fatal("小文件单流传输结果不对")
	}
	if dst.writeAtCalls != 0 {
		t.Fatalf("小文件不应调用 WriteAt，实际 %d 次", dst.writeAtCalls)
	}
}

// 分片读失败必须上抛，由调用方决定是否回退。
func TestChunkedCopyReportsSourceFailure(t *testing.T) {
	size := 3 * chunkSize
	src := newFakeSource(size)
	src.failAtOff = chunkSize // 从第二个分片开始读失败
	dst := &fakeTarget{}

	err := chunkedCopy(src, dst, int64(size), nil)
	if err == nil {
		t.Fatal("分片读失败应返回错误")
	}
}

// 分片失败且回退通道也起不来时，错误必须可见。
func TestTransferThroughReportsResetFailure(t *testing.T) {
	size := 2 * chunkSize
	src := newFakeSource(size)
	dst := &fakeTarget{rejectWriteAt: true}
	var events []model.TransferProgress

	_, err := transferThrough(dst, src, int64(size), newProgress("upload", int64(size), &events), func() (transferTarget, error) {
		return nil, errors.New("simulated reset failure")
	})
	if err == nil {
		t.Fatal("回退失败时应返回错误")
	}
}

// 端到端：大于阈值的文件经真实 SFTP 服务器上传/下载后逐字节一致，
// 进度收尾到总量，临时 .part 文件不残留。
func TestChunkedTransferLargeFileRoundTrip(t *testing.T) {
	root := t.TempDir()
	serverAddr, stop := startRichServer(t, root)
	defer stop()
	m, id := openTestSession(t, serverAddr, filepath.Join(t.TempDir(), "known_hosts"))

	payload := make([]byte, 3*chunkSize+12345)
	rand.New(rand.NewSource(2)).Read(payload)
	localFile := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(localFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	uploads := []model.TransferProgress{}
	m.OnTransfer = func(p model.TransferProgress) {
		mu.Lock()
		defer mu.Unlock()
		if p.Direction == "upload" {
			uploads = append(uploads, p)
		}
	}

	rec, err := m.SFTPUpload(id, localFile, root, false)
	if err != nil {
		t.Fatalf("SFTPUpload: %v", err)
	}
	if rec.Size != int64(len(payload)) {
		t.Fatalf("上传 %d 字节，应为 %d", rec.Size, len(payload))
	}
	remote, err := os.ReadFile(filepath.Join(root, "big.bin"))
	if err != nil {
		t.Fatalf("read uploaded file: %v", err)
	}
	if !bytes.Equal(remote, payload) {
		t.Fatal("上传后内容不一致")
	}
	if _, err := os.Stat(filepath.Join(root, "big.bin.part")); err == nil {
		t.Fatal("远端临时 .part 文件应已改名消失")
	}
	mu.Lock()
	lastUp := uploads[len(uploads)-1]
	mu.Unlock()
	if !lastUp.Done || lastUp.Current != lastUp.Total || lastUp.Total != int64(len(payload)) {
		t.Fatalf("上传进度未收尾到总量: %+v", lastUp)
	}

	localDir := t.TempDir()
	if _, err := m.SFTPDownload(id, filepath.Join(root, "big.bin"), localDir); err != nil {
		t.Fatalf("SFTPDownload: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(localDir, "big.bin"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("下载后内容不一致")
	}
	if _, err := os.Stat(filepath.Join(localDir, "big.bin.part")); err == nil {
		t.Fatal("本地临时 .part 文件应已改名消失")
	}
}
