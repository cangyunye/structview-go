package edit

import (
	"bytes"
	"fmt"
	"testing"
)

func bigDelimited(lines int) []byte {
	var buf bytes.Buffer
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&buf, "M%08d|20261001|%08d|CNY|00|备注%d\r\n", i, i, i)
	}
	return buf.Bytes()
}

func BenchmarkOpen100k(b *testing.B) {
	data := bigDelimited(100000)
	s := t2Spec(false)
	for i := 0; i < b.N; i++ {
		if _, err := Open(data, s, "delimited", "utf-8", ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildBatch100k(b *testing.B) {
	data := bigDelimited(100000)
	s := t2Spec(false)
	for i := 0; i < b.N; i++ {
		d, err := Open(data, s, "delimited", "utf-8", "")
		if err != nil {
			b.Fatal(err)
		}
		if _, err := d.Build([]Assignment{A("*", "状态", "01")}, Strict); err != nil {
			b.Fatal(err)
		}
	}
}
