package fx

import "strconv"

func f() {
	v, err := strconv.ParseFloat("1", 64)
	_, _ = v, err
}
