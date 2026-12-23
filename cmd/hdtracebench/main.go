// Command hdtracebench tells whether this scope draws the touch layout's
// traces by software fast enough (the touch design's check U6): it draws four
// channels in memory, times the pictures and prints a table. It touches no
// hardware and no setting. With -fb it also copies the pictures to the
// screen, which it puts back at the end; that is the full measurement, for a
// 1024x600 screen of 32 bits a pixel (the SDS800X HD) with no other program
// drawing on it.
//
//	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o hdtracebench ./cmd/hdtracebench
//	./hdtracebench -fb /dev/fb0
//
// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/labeth/open-dso-core/render/hdtracebench"
)

// TRLC-LINKS: REQ-DSO-021
func main() {
	fb := flag.String("fb", "", "also copy the pictures to this framebuffer, as /dev/fb0")
	each := flag.Duration("each", 2*time.Second, "how long to draw each scene")
	flag.Parse()
	if err := run(*fb, *each); err != nil {
		fmt.Fprintln(os.Stderr, "hdtracebench:", err)
		os.Exit(1)
	}
}

// run measures, on the framebuffer at path when one is given.
// TRLC-LINKS: REQ-DSO-021
func run(path string, each time.Duration) error {
	fmt.Printf("%s/%s, %d processors, %s\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.Version())
	o := hdtracebench.Options{Each: each}
	if path != "" {
		page, done, err := mapPage(path, hdtracebench.PageBytes)
		if err != nil {
			return err
		}
		defer done()
		o.Page = page
	} else {
		fmt.Println("no -fb: the copy to the screen is timed in ordinary memory, a scope's is slower")
	}
	hdtracebench.Run(os.Stdout, o)
	return nil
}
