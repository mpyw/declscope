package qualifytestns

//declscope:shared
func build() int { return 3 } // want `func build does not carry namespace "helpers" anywhere in its name; move it to the file it belongs to, or give it a name that carries "helpers" \(helpersBuild is one candidate, not necessarily the best\)`
