// Command probe connects to an MCP endpoint with the SDK client (newest
// protocol), to check the server end to end.
//
//	probe <url>                         list tools and call ping
//	probe <url> <tool> '<json args>'    call one tool and print its text
package main

import (
	"context"
	"encoding/json"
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
	if len(os.Args) >= 3 {
		args := map[string]any{}
		if len(os.Args) >= 4 {
			if err := json.Unmarshal([]byte(os.Args[3]), &args); err != nil {
				log.Fatal("args: ", err)
			}
		}
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: os.Args[2], Arguments: args})
		if err != nil {
			log.Fatal("call: ", err)
		}
		if res.IsError {
			fmt.Print("ERROR: ")
		}
		fmt.Println(res.Content[0].(*mcp.TextContent).Text)
		return
	}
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
