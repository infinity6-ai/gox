package navz

import (
	"fmt"
	"strings"

	"github.com/infinity6-ai/gox/commonz/strconvz"
)

type navPath struct {
	sb strings.Builder
}

func (n *navPath) AppendString(v string) {
	if n.sb.Len() > 0 {
		n.sb.WriteRune('.')
	}
	n.sb.WriteString(v)
}

func (n *navPath) AppendInt(v int) {
	n.sb.WriteRune('[')
	n.sb.WriteString(strconvz.FormatNumber(v))
	n.sb.WriteRune(']')
}

func (n *navPath) AppendAny(v any) {
	if n.sb.Len() > 0 {
		n.sb.WriteRune('.')
	}
	n.sb.WriteString(fmt.Sprintf("%v", v))
}

func (n *navPath) AppendAll(path ...any) *navPath {
	for _, p := range path {
		switch v := p.(type) {
		case string:
			n.AppendString(v)
		case int:
			n.AppendInt(v)
		default:
			n.AppendAny(v)
		}
	}
	return n
}

func (n *navPath) String() string {
	return n.sb.String()
}

func FormatPath(path ...any) string {
	return (&navPath{}).AppendAll(path...).String()
}
