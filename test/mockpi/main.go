// Command pi-mock impersonates the pi binary for protocol-level tests and
// manual runs. See internal/mockpi for the script env knobs.
//
//	go build -o test/mockpi/bin/pi-mock ./test/mockpi
//	PI_GO_SDK_MOCK_SCRIPT=dialog test/mockpi/bin/pi-mock --mode rpc
package main

import (
	"os"

	"github.com/Obedience-Corp/pi-go-sdk/internal/mockpi"
)

func main() {
	os.Exit(mockpi.Run(os.Args[1:], os.Stdin, os.Stdout))
}
