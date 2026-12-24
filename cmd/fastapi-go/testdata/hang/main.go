// Command hang ignores its arguments and never answers: the program that an export has to
// give up on.
package main

import "time"

func main() { time.Sleep(time.Hour) }
