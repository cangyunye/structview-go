package render

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

func showHexdump(p *Printer, data []byte) error {
	total := len(data)
	n := total
	if n > 4096 {
		n = 4096
	}
	title := fmt.Sprintf("hexdump（前 %d 字节 / 共 %d 字节）", n, total)
	if err := p.Println(p.Styled(lipgloss.NewStyle().Faint(true), title)); err != nil {
		return err
	}
	for off := 0; off < n; off += 16 {
		end := off + 16
		if end > n {
			end = n
		}
		var hexParts []string
		var ascii strings.Builder
		for i := off; i < end; i++ {
			hexParts = append(hexParts, fmt.Sprintf("%02x", data[i]))
			if data[i] >= 32 && data[i] <= 126 {
				ascii.WriteByte(data[i])
			} else {
				ascii.WriteString("·")
			}
		}
		padding := strings.Repeat("   ", 16-(end-off))
		line := fmt.Sprintf("%08x  %s%s  |%s|", off, strings.Join(hexParts, " "), padding, ascii.String())
		if err := p.Println(line); err != nil {
			return err
		}
	}
	return nil
}
