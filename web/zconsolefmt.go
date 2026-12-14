package web

// The console's format specifiers (the Console standard's Formatter): a
// first argument that's a string takes the arguments after it into its
// %s, %d, %i, %f, %o, %O and %c, and %% is a %. %c's argument is CSS the
// console's text has no use for: it's taken, and dropped.

import (
	"math"
	"strconv"
	"strings"
)

// consoleFormat formats f with args[1:]: strs are the arguments as text,
// num an argument as a number. It gives the text, and how many arguments
// after f it took.
func consoleFormat(f string, strs []string, num func(i int) float64) (string, int) {
	if !strings.Contains(f, "%") {
		return f, 0
	}
	var sb strings.Builder
	next := 1
	for i := 0; i < len(f); i++ {
		c := f[i]
		if c != '%' || i+1 >= len(f) {
			sb.WriteByte(c)
			continue
		}
		verb := f[i+1]
		if verb == '%' {
			sb.WriteByte('%')
			i++
			continue
		}
		if !strings.ContainsRune("sdifoOc", rune(verb)) || next >= len(strs) {
			sb.WriteByte(c)
			continue
		}
		switch verb {
		case 's', 'o', 'O':
			sb.WriteString(strs[next])
		case 'd', 'i':
			sb.WriteString(consoleNumber(math.Trunc(num(next))))
		case 'f':
			sb.WriteString(consoleNumber(num(next)))
		case 'c':
		}
		next++
		i++
	}
	return sb.String(), next - 1
}

// consoleNumber is a number as the console shows one.
func consoleNumber(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Infinity"
	case math.IsInf(v, -1):
		return "-Infinity"
	case v == 0:
		return "0"
	case math.Abs(v) >= 1e21 || math.Abs(v) < 1e-6:
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// consoleFormatted is a console call's texts with the first one's
// specifiers applied (the arguments it took gone).
func consoleFormatted(first bool, strs []string, num func(i int) float64) []string {
	if !first || len(strs) == 0 {
		return strs
	}
	s, took := consoleFormat(strs[0], strs, num)
	return append([]string{s}, strs[1+took:]...)
}
