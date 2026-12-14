package checker

import (
	_ "embed"
	"strings"
)

//go:embed assets/wcmp.cpp
var tokens string

//go:embed assets/rcmp.cpp
var numbers string

// Templates only supply editable source. The saved bytes, never a template
// name, determine the build digest and the checker pinned to a judge run.
type Template struct {
	File  string `json:"file"`
	Label string `json:"label"`
	Code  string `json:"code"`
}

func Templates() []Template {
	out := []Template{{"text.cpp", "文本比对（默认）", Default}, {"wcmp.cpp", "逐词比对", tokens}}
	for _, prec := range []struct{ power, label string }{{"4", "10⁻⁴"}, {"6", "10⁻⁶"}, {"9", "10⁻⁹"}} {
		out = append(out, Template{"rcmp" + prec.power + ".cpp", "浮点误差 " + prec.label, strings.Replace(numbers, "1e-6L", "1e-"+prec.power+"L", 1)})
	}
	return out
}
