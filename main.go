package main

import (
	"nsgo/build"
	"nsgo/flags"
	"nsgo/msg"
	"nsgo/tools"
	"os"
)

func main() {
	msg.Check()
	if err := build.Init(); err != nil {
		if err.Code() == tools.JustHelp {
			msg.SUCCESSln("help guide provided")
			os.Exit(0)
		}
		msg.ERRORln(err)
		if err.Code() != tools.ErrFileNotFound {
			flags.PrintHelp()
		}
		os.Exit(1)
	}
	if err := build.Campaign(); err != nil {
		msg.ERRORln(err)
		os.Exit(1)
	}
	msg.SUCCESSln(build.Success)
}
