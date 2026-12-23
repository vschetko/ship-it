package fx

import "time"

func f() {
	<-time.After(0)
}
