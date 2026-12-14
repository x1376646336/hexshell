package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"hexshell/internal/model"
)

// 分片并行传输。
//
// 单流 io.Copy 每 32 KiB 就要等一次往返，链路稍有延迟吞吐就塌。这里把文件切成
// 固定大小的分片，多个 worker 通过 ReadAt/WriteAt 在不同偏移上并行读写，让往返
// 重叠起来；分片路径失败时（例如服务器不接受乱序写入）丢弃半截数据、退回原来的
// 单流模式重传，因此慢服务器只是慢，不会坏。
const (
	chunkSize      = 1 << 20 // 每片 1 MiB
	chunkWorkers   = 4       // 并行 worker 数
	minChunkedSize = 2 << 20 // 小于 2 MiB 直接单流，更快也更稳
)

// transferProgress 汇聚分片完成的字节数，并按时间节流上报进度。
type transferProgress struct {
	mu       sync.Mutex
	emitMu   sync.Mutex
	current  int64
	lastEmit time.Time
	meta     model.TransferProgress
	emit     func(model.TransferProgress)
	ctx      context.Context
}

var errTransferCanceled = errors.New("传输已取消")

func (p *transferProgress) canceled() bool {
	return p != nil && p.ctx != nil && p.ctx.Err() != nil
}

func (p *transferProgress) checkCanceled() error {
	if p.canceled() {
		return errTransferCanceled
	}
	return nil
}

// add 累计完成字节；距上次上报超过 300ms 或已到总量时发一次进度。
func (p *transferProgress) add(n int64) {
	if p == nil || n <= 0 {
		return
	}
	var (
		shouldEmit bool
		ev         model.TransferProgress
	)
	p.mu.Lock()
	p.current += n
	if p.emit != nil && (time.Since(p.lastEmit) > 300*time.Millisecond || p.current >= p.meta.Total) {
		p.lastEmit = time.Now()
		ev = p.meta
		ev.Current = p.current
		shouldEmit = true
	}
	p.mu.Unlock()
	if shouldEmit {
		p.emitMu.Lock()
		p.emit(ev)
		p.emitMu.Unlock()
	}
}

// flush 补发一次进度。分片按完成累加，收尾时未必刚好触发节流。
func (p *transferProgress) flush() {
	if p == nil {
		return
	}
	p.mu.Lock()
	emit := p.emit
	ev := p.meta
	ev.Current = p.current
	p.mu.Unlock()
	if emit != nil {
		p.emitMu.Lock()
		emit(ev)
		p.emitMu.Unlock()
	}
}

// restart 在回退单流前把进度清零：重传是从头开始，不应继续累加。
func (p *transferProgress) restart() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current = 0
	p.lastEmit = time.Time{}
}

// verb 返回进度方向对应的中文动词，用于错误信息。
func (p *transferProgress) verb() string {
	if p != nil && p.meta.Direction == "upload" {
		return "上传"
	}
	if p != nil && p.meta.Direction == "copy" {
		return "复制"
	}
	return "下载"
}

// progressWriter 是单流路径的进度包装。
type progressWriter struct {
	w  io.Writer
	pr *transferProgress
}

func (p *progressWriter) Write(b []byte) (int, error) {
	if err := p.pr.checkCanceled(); err != nil {
		return 0, err
	}
	n, err := p.w.Write(b)
	p.pr.add(int64(n))
	if err == nil {
		err = p.pr.checkCanceled()
	}
	return n, err
}

type contextReader struct {
	r  io.Reader
	pr *transferProgress
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.pr.checkCanceled(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	if err == nil {
		err = r.pr.checkCanceled()
	}
	return n, err
}

// transferSource 是传输来源：单流走 Read，分片走 ReadAt。
type transferSource interface {
	io.Reader
	io.ReaderAt
}

// transferTarget 是传输目的地：单流走 Write，分片走 WriteAt。
type transferTarget interface {
	io.Writer
	io.WriterAt
}

// transferThrough 把 size 字节从 src 搬到 dst。
//
// 优先分片并行；失败时调用 reset 换一个干净的目的地（调用方负责丢弃半截数据）
// 并退回单流 io.Copy 重传。返回实际写入的字节数。
func transferThrough(dst transferTarget, src transferSource, size int64, pr *transferProgress, reset func() (transferTarget, error)) (int64, error) {
	if err := pr.checkCanceled(); err != nil {
		return 0, err
	}
	var chunkErr error
	if size >= minChunkedSize {
		if err := chunkedCopy(src, dst, size, pr); err != nil {
			chunkErr = err
			if errors.Is(err, errTransferCanceled) {
				return 0, err
			}
		} else {
			pr.flush()
			return size, nil
		}
	}

	if chunkErr != nil {
		fresh, resetErr := reset()
		if resetErr != nil {
			return 0, fmt.Errorf("%s中断（分片并行失败且无法回退单流）: %v / %w", pr.verb(), chunkErr, resetErr)
		}
		dst = fresh
		pr.restart()
	}

	written, err := io.Copy(&progressWriter{w: dst, pr: pr}, &contextReader{r: src, pr: pr})
	pr.flush()
	if err != nil {
		if chunkErr != nil {
			return written, fmt.Errorf("%s中断: %w（分片并行失败: %v）", pr.verb(), err, chunkErr)
		}
		return written, fmt.Errorf("%s中断: %w", pr.verb(), err)
	}
	return written, nil
}

// chunkedCopy 用并行分片把 [0, size) 从 src 搬到 dst。
// 任一分片出错即取消其余分片并返回错误，由调用方决定是否回退。
func chunkedCopy(src io.ReaderAt, dst io.WriterAt, size int64, pr *transferProgress) error {
	jobs := make(chan int64)
	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	var failed bool
	var mu sync.Mutex

	workers := chunkWorkers
	if n := int((size + chunkSize - 1) / chunkSize); n < workers {
		workers = n
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, chunkSize)
			for off := range jobs {
				if err := pr.checkCanceled(); err != nil {
					mu.Lock()
					if !failed {
						failed = true
						errCh <- err
					}
					mu.Unlock()
					continue
				}
				// 失败后继续排空 jobs，避免生产者阻塞。
				mu.Lock()
				stop := failed
				mu.Unlock()
				if stop {
					continue
				}
				n := chunkSize
				if remain := size - off; remain < int64(n) {
					n = int(remain)
				}
				if _, err := io.ReadFull(io.NewSectionReader(src, off, int64(n)), buf[:n]); err != nil {
					mu.Lock()
					if !failed {
						failed = true
						errCh <- fmt.Errorf("读取分片失败: %w", err)
					}
					mu.Unlock()
					continue
				}
				if err := writeFullAt(dst, buf[:n], off); err != nil {
					mu.Lock()
					if !failed {
						failed = true
						errCh <- fmt.Errorf("写入分片失败: %w", err)
					}
					mu.Unlock()
					continue
				}
				pr.add(int64(n))
			}
		}()
	}

stopProduction:
	for off := int64(0); off < size; off += chunkSize {
		mu.Lock()
		stopped := failed
		mu.Unlock()
		if stopped {
			break stopProduction
		}
		select {
		case jobs <- off:
		case <-pr.ctxDone():
			mu.Lock()
			if !failed {
				failed = true
				errCh <- errTransferCanceled
			}
			mu.Unlock()
			break stopProduction
		}
	}
	close(jobs)
	wg.Wait()

	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}

func (p *transferProgress) ctxDone() <-chan struct{} {
	if p == nil || p.ctx == nil {
		return nil
	}
	return p.ctx.Done()
}

// writeFullAt 写完整个 buf 或返回错误（io.WriterAt 语义）。
func writeFullAt(dst io.WriterAt, buf []byte, off int64) error {
	n, err := dst.WriteAt(buf, off)
	if err != nil {
		return err
	}
	if n != len(buf) {
		return errors.New("短写")
	}
	return nil
}
