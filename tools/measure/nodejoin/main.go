// Command nodejoin joins this PADDOCK_HOME to a Hub as a dial-in node and
// exits, without starting the node's agentd. `paddock node join` starts the
// agentd at once on the default ports (3535, 3536), which a development
// machine beside an installed Paddock must not touch. After nodejoin, run
// the node on ports of your own:
//
//	PADDOCK_HOME=<node home> go run ./tools/measure/nodejoin 127.0.0.1:<hub nodes port> <code>
//	PADDOCK_HOME=<node home> paddock agentd --node --listen 127.0.0.1:<N> --gateway-listen 127.0.0.1:<N+1>
//
// The code comes from the Hub: POST /v1/nodes/invite on its agentd.
package main

import (
	"context"
	"fmt"
	"os"

	"paddock/internal/config"
	"paddock/internal/nodes"
)

func main() {
	if len(os.Args) < 3 || os.Getenv("PADDOCK_HOME") == "" {
		fmt.Fprintln(os.Stderr, "usage: PADDOCK_HOME=<node home> nodejoin HUB:PORT CODE [NAME]")
		os.Exit(2)
	}
	name := "measure-node"
	if len(os.Args) > 3 {
		name = os.Args[3]
	}
	jc, err := nodes.Join(context.Background(), config.Home(), os.Args[1], os.Args[2], name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "join:", err)
		os.Exit(1)
	}
	fmt.Printf("joined %s as %q\n", jc.Hub, jc.Name)
}
