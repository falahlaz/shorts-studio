// Command probe connects to an MCP endpoint with the SDK client (newest
// protocol) and calls ping, to check the server end to end.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	ctx := context.Background()
	c := mcp.NewClient(&mcp.Implementation{Name: "probe", Version: "1"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: os.Args[1]}, nil)
	if err != nil {
		log.Fatal("connect: ", err)
	}
	defer s.Close()
	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		log.Fatal("list: ", err)
	}
	for _, t := range tools.Tools {
		fmt.Print(t.Name, " ")
	}
	fmt.Println()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "ping", Arguments: map[string]any{"note": "probe"}})
	if err != nil {
		log.Fatal("call: ", err)
	}
	fmt.Println(res.Content[0].(*mcp.TextContent).Text)
}
