package zz

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat/markdown"
)

var t0 = []string{"", ">", "> ", "- ", "+ ", "1. ", "  ", "\t", "[^1]: ", "[^1]", "[a]: b", "[a]", "# ", "=", "---", "```", "~~~", "<div>", "<!--", "<a ", "</a", "<", "&", "&amp;", "[", "]", "![", "](", ")", "(", "*", "**", "_", "~~", "`", "``", "\\", "|", "|-", "www.a.b", "http://", "a@b.c", ":", "a", " ", "\n", "\n\n", "\u00a0", "\u00a0\n", "\u0085\n", "\u3000\n", "\"", "'", "[ ] ", "<?", "<![CDATA[", "\x00", "[^a]:\n"}

func TestM(t *testing.T) {
	const n = 1 << 20
	for _, a := range t0 {
		for _, b := range t0[1:] {
			for _, head := range []string{"", "[^1]: x\n\n", "- a\n\n  "} {
				p := a + b
				if head != "" && !strings.Contains(p, "\n") && len(p) > 3 {
					continue
				}
				s := head + strings.Repeat(p, n/len(p))
				st := time.Now()
				_, err := markdown.Read([]byte(s))
				if d := time.Since(st); d > 1200*time.Millisecond {
					fmt.Printf("%q %q %v %v\n", head, p, d, err != nil)
				}
			}
		}
	}
}
