package manage

import (
	"strconv"
	"strings"
)

// A bounded decoder accepts both modern SGR and legacy X10 wheel reports.
// Other input is consumed without echoing or leaking into the next menu.
type ctTerminalInput struct{ pending string }

func (d *ctTerminalInput) feed(data []byte) int {
	delta := 0
	for _, c := range data {
		if c == 27 {
			d.pending = "\033"
			continue
		}
		if d.pending == "" {
			continue
		}
		d.pending += string(c)
		if len(d.pending) > 64 {
			d.pending = ""
			continue
		}
		s := d.pending
		if s == "\033[" || s == "\033O" {
			continue
		}
		if strings.HasPrefix(s, "\033[M") {
			if len(s) < 6 {
				continue
			}
			if len(s) == 6 {
				delta += ctTerminalWheel(int(s[3]) - 32)
			}
			d.pending = ""
			continue
		}
		if strings.HasPrefix(s, "\033[<") {
			if c == 'M' || c == 'm' {
				if c == 'M' {
					fields := strings.Split(s[3:len(s)-1], ";")
					if len(fields) == 3 {
						button, err := strconv.Atoi(fields[0])
						if err == nil {
							delta += ctTerminalWheel(button)
						}
					}
				}
				d.pending = ""
			} else if c != '<' && c != ';' && (c < '0' || c > '9') {
				d.pending = ""
			}
			continue
		}
		if c >= 0x40 && c <= 0x7e {
			switch s {
			case "\033[A", "\033OA", "\033[5~":
				delta--
			case "\033[B", "\033OB", "\033[6~":
				delta++
			}
			d.pending = ""
		}
	}
	return delta
}

func ctTerminalWheel(button int) int {
	switch button & 0x43 {
	case 64:
		return -1
	case 65:
		return 1
	default:
		return 0
	}
}
