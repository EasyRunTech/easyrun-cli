package api

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func collectSSE(t *testing.T, in string) []SSEEvent {
	t.Helper()
	var got []SSEEvent
	if err := ReadSSE(strings.NewReader(in), func(ev SSEEvent) error {
		got = append(got, ev)
		return nil
	}); err != nil {
		t.Fatalf("ReadSSE: %v", err)
	}
	return got
}

func TestReadSSE(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     []SSEEvent
	}{
		{"bentuk panel", "event: log\ndata: #1 [internal] load build definition\n\nevent: log\ndata: #2 DONE 0.1s\n\nevent: end\ndata: {}\n\n",
			[]SSEEvent{{"log", "#1 [internal] load build definition"}, {"log", "#2 DONE 0.1s"}, {"end", "{}"}}},
		{"CRLF", "event: log\r\ndata: halo\r\n\r\nevent: end\r\ndata: {}\r\n\r\n",
			[]SSEEvent{{"log", "halo"}, {"end", "{}"}}},
		{"hanya satu spasi dibuang", "event:log\ndata:  dua spasi\n\n", []SSEEvent{{"log", " dua spasi"}}},
		{"baris log kosong tetap event", "event: log\ndata: \n\nevent: log\ndata\n\n", []SSEEvent{{"log", ""}, {"log", ""}}},
		{"titik dua di dalam data", "event: log\ndata: a: b: c\n\n", []SSEEvent{{"log", "a: b: c"}}},
		{"data banyak baris digabung", "data: satu\ndata: dua\n\n", []SSEEvent{{"", "satu\ndua"}}},
		{"komentar, id, retry, field asing diabaikan", ": detak\n\nid: 7\nretry: 100\nlain: x\nevent: log\ndata: isi\n\n", []SSEEvent{{"log", "isi"}}},
		{"baris kosong beruntun tidak membuat event", "\n\n\nevent: log\ndata: x\n\n\n\n", []SSEEvent{{"log", "x"}}},
		{"event terputus di tengah dibuang", "event: log\ndata: utuh\n\nevent: log\ndata: terpot", []SSEEvent{{"log", "utuh"}}},
		{"event tanpa baris kosong penutup dibuang", "event: log\ndata: utuh\n\nevent: end\ndata: {}\n", []SSEEvent{{"log", "utuh"}}},
		{"kosong", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := collectSSE(t, tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("dapat %#v\nmau   %#v", got, tc.want)
			}
		})
	}
}

func TestReadSSEBarisRaksasaDipotong(t *testing.T) {
	big := strings.Repeat("x", maxSSELine*2)
	got := collectSSE(t, "event: log\ndata: "+big+"\n\nevent: log\ndata: sesudah\n\n")
	if len(got) != 2 || got[1].Data != "sesudah" {
		t.Fatalf("event sesudah baris raksasa hilang: %d event", len(got))
	}
	if n := len(got[0].Data); n == 0 || n > maxSSELine {
		t.Fatalf("panjang data %d, mau 1..%d", n, maxSSELine)
	}
}

type errReader struct {
	data string
	err  error
}

func (r *errReader) Read(p []byte) (int, error) {
	if r.data == "" {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestReadSSEGalat(t *testing.T) {
	stop := errors.New("berhenti")
	n := 0
	err := ReadSSE(strings.NewReader("data: a\n\ndata: b\n\n"), func(SSEEvent) error { n++; return stop })
	if !errors.Is(err, stop) || n != 1 {
		t.Fatalf("galat fn: %v setelah %d event", err, n)
	}
	putus := errors.New("sambungan putus")
	var got []SSEEvent
	err = ReadSSE(&errReader{data: "event: log\ndata: a\n\nevent: log\n", err: putus}, func(ev SSEEvent) error { got = append(got, ev); return nil })
	if !errors.Is(err, putus) || len(got) != 1 {
		t.Fatalf("galat baca: %v, %d event", err, len(got))
	}
	if err := ReadSSE(&errReader{data: "data: a\n\n", err: io.EOF}, func(SSEEvent) error { return nil }); err != nil {
		t.Fatalf("EOF bersih: %v", err)
	}
}
