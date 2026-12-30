//go:build !windows

package main

import "fmt"

func alert(s string)          { fmt.Println(s) }
func openPath(p string) error { return fmt.Errorf("윈도에서만 됩니다") }
func runWindow(url string, wait func()) {
	fmt.Println(url)
	wait()
}
func pickFolder() (string, error) { return "", fmt.Errorf("윈도에서만 됩니다") }
