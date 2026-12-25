// Prints a password hash, for TestBuiltProgramUsesProductionCost.
package main

import (
	"fmt"
	"os"

	"panel/internal/auth"
)

func main() {
	h, err := auth.HashPassword("correct horse")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(h)
}
