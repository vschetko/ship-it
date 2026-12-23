package fx

func f(c chan int) {
	c <- 1
}
