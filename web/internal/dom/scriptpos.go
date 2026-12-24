package dom

import (
	"strings"
	"unicode/utf16"

	"golang.org/x/net/html/atom"
)

// scriptPositions finds where each inline <script>'s text starts in
// src, the document's source (line and column from 1, the column in
// UTF-16 units, as a browser counts them): for its scripts' positions
// in errors and stacks. Each is looked for after the last, just after
// a tag's '>'.
func scriptPositions(root *Node, data []byte) map[*Node][2]int {
	var src string
	var pos map[*Node][2]int
	from, line, lineStart := 0, 1, 0 // (the line counted to from)
	root.walkAll(func(n *Node) bool {
		if !n.Is(atom.Script) || n.FirstChild == nil {
			return true
		}
		text := n.TextContent()
		if text == "" {
			return false
		}
		if src == "" {
			// (newlines as the parser makes them)
			src = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data))
		}
		at := -1
		for k := from; k < len(src); {
			i := strings.Index(src[k:], text)
			if i < 0 {
				break
			}
			if k+i > 0 && src[k+i-1] == '>' {
				at = k + i
				break
			}
			k += i + 1
		}
		if at < 0 {
			return false
		}
		for i := from; i < at; i++ {
			if src[i] == '\n' {
				line, lineStart = line+1, i+1
			}
		}
		col := 1
		for _, r := range src[lineStart:at] {
			col += utf16.RuneLen(r)
		}
		if pos == nil {
			pos = map[*Node][2]int{}
		}
		pos[n] = [2]int{line, col}
		from = at
		return false
	})
	return pos
}
