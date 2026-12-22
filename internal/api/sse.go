package api

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// maxSSELine — satu baris aliran SSE lebih panjang dari ini dipotong (sisanya
// dibuang), supaya server yang rusak tidak menghabiskan memori.
const maxSSELine = 256 << 10

// maxSSEData — batas gabungan baris `data:` satu event.
const maxSSEData = 1 << 20

// SSEEvent — satu event Server-Sent Events. Event kosong = "message".
type SSEEvent struct {
	Event string
	Data  string
}

// ReadSSE — baca aliran text/event-stream dan panggil fn untuk tiap event
// (dikirim saat baris kosong). Aturan WHATWG yang dipakai: baris berawalan
// ":" adalah komentar; "nama: nilai" membuang SATU spasi setelah titik dua;
// beberapa baris `data:` digabung dengan "\n"; akhir baris LF, CRLF, atau CR
// yang diikuti LF; event tanpa baris kosong penutup (aliran terputus di
// tengah) dibuang. Kembali nil saat aliran habis, galat fn apa adanya.
func ReadSSE(r io.Reader, fn func(SSEEvent) error) error {
	br := bufio.NewReaderSize(r, 32<<10)
	var ev SSEEvent
	var data []string
	size := 0
	hasData := false
	for {
		line, err := readSSELine(br)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if line == "" {
			if hasData || ev.Event != "" {
				ev.Data = strings.Join(data, "\n")
				if err := fn(ev); err != nil {
					return err
				}
			}
			ev, data, size, hasData = SSEEvent{}, data[:0], 0, false
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		name, val, _ := strings.Cut(line, ":")
		val = strings.TrimPrefix(val, " ")
		switch name {
		case "event":
			ev.Event = val
		case "data":
			hasData = true
			if size+len(val) <= maxSSEData {
				data = append(data, val)
				size += len(val) + 1
			}
		}
	}
}

// readSSELine — satu baris tanpa akhir baris; io.EOF hanya bila tidak ada
// lagi baris LENGKAP (potongan tanpa akhir baris di ujung aliran dibuang:
// itu event yang terputus).
func readSSELine(br *bufio.Reader) (string, error) {
	var sb strings.Builder
	for {
		chunk, err := br.ReadSlice('\n')
		if room := maxSSELine - sb.Len(); room > 0 {
			sb.Write(chunk[:min(len(chunk), room)])
		}
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", err
		}
	}
	return strings.TrimSuffix(strings.TrimSuffix(sb.String(), "\n"), "\r"), nil
}
