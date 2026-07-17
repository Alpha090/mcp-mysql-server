package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/tools"
	"os"
	"strings"
)

// ToolHandler provides query execution and connection management.
type ToolHandler interface {
	RunQuery(ctx context.Context, query string) (interface{}, error)
	SwitchConnection(name string) (string, error)
	AddConnection(name, host, description string) (string, error)
	RemoveConnection(name string) (string, error)
	UpdateConnection(name, host, description string) (string, error)
	ListConnections() []tools.ConnectionInfo
}

// Server handles MCP protocol communication.
type Server struct {
	protocol    *Protocol
	toolHandler ToolHandler
	log         *logger.Logger
}

// NewServer creates a new MCP server.
func NewServer(toolHandler ToolHandler, log *logger.Logger) *Server {
	return &Server{
		protocol:    NewProtocol(os.Stdin, os.Stdout, log),
		toolHandler: toolHandler,
		log:         log,
	}
}

// Run starts the MCP server and processes requests.
func (s *Server) Run(ctx context.Context) error {
	for {
		req, err := s.protocol.ReadRequest()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			s.log.Error("Failed to read request: %v", err)
			continue
		}

		if req == nil {
			continue
		}

		if err := s.handleRequest(ctx, req); err != nil {
			s.log.Error("Failed to handle request: %v", err)
			if req.ID != nil {
				_ = s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Internal error: %v", err), nil)
			}
		}
	}
}

func (s *Server) handleRequest(ctx context.Context, req *JSONRPCRequest) error {
	if req.ID == nil {
		switch req.Method {
		case "notifications/initialized":
			s.log.Info("Client initialized")
			return nil
		default:
			s.log.Warn("Unknown notification method: %s", req.Method)
			return nil
		}
	}

	switch req.Method {
	case "initialize":
		return s.handleInitialize(req)
	case "tools/list":
		return s.handleToolsList(req)
	case "tools/call":
		return s.handleToolsCall(ctx, req)
	default:
		return s.protocol.WriteError(req.ID, -32601, "Method not found", nil)
	}
}

func (s *Server) handleInitialize(req *JSONRPCRequest) error {
	result := InitializeResult{
		ProtocolVersion: "2024-11-05",
		Capabilities: map[string]interface{}{
			"tools": map[string]interface{}{},
		},
		ServerInfo: ServerInfo{
			Name:    "mcp-mysql-server",
			Version: "1.0.0",
		},
	}
	return s.protocol.WriteResult(req.ID, result)
}

func (s *Server) handleToolsList(req *JSONRPCRequest) error {
	conns := s.toolHandler.ListConnections()
	connNames := make([]interface{}, len(conns))
	var descParts []string
	for i, c := range conns {
		connNames[i] = c.Name
		label := fmt.Sprintf("%s (%s)", c.Name, c.Host)
		if c.Description != "" {
			label += fmt.Sprintf(" - %s", c.Description)
		}
		if c.Active {
			label += " [ACTIVE]"
		}
		descParts = append(descParts, label)
	}

	connListDesc := "None"
	if len(descParts) > 0 {
		connListDesc = strings.Join(descParts, ", ")
	}

	toolsList := []Tool{
		{
			Name:        "run_query",
			Description: "Execute a SQL query on the active MySQL connection. You must call switch_connection first to select a connection.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"query": map[string]interface{}{
						"type":        "string",
						"description": "The SQL query to execute",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "switch_connection",
			Description: fmt.Sprintf("Select the active MySQL connection. You MUST call this before run_query. Available: %s", connListDesc),
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name of the connection to switch to",
						"enum":        connNames,
					},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "add_connection",
			Description: "Add a new MySQL connection. Provide a unique name and host IP, and an optional description.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Unique name for the connection",
					},
					"host": map[string]interface{}{
						"type":        "string",
						"description": "MySQL host IP address",
					},
					"description": map[string]interface{}{
						"type":        "string",
						"description": "Optional human-readable description of the connection",
					},
				},
				"required": []string{"name", "host"},
			},
		},
		{
			Name:        "remove_connection",
			Description: fmt.Sprintf("Remove a MySQL connection. Available: %s", connListDesc),
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name of the connection to remove",
						"enum":        connNames,
					},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "update_connection",
			Description: fmt.Sprintf("Update the host and/or description of an existing MySQL connection. Provide at least one of host or description. Available: %s", connListDesc),
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name of the connection to update",
						"enum":        connNames,
					},
					"host": map[string]interface{}{
						"type":        "string",
						"description": "New MySQL host IP address (optional)",
					},
					"description": map[string]interface{}{
						"type":        "string",
						"description": "New human-readable description (optional)",
					},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "list_connections",
			Description: "List all configured MySQL connections with their host, description, and which one is active.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}

	result := ToolsListResult{Tools: toolsList}
	return s.protocol.WriteResult(req.ID, result)
}

func (s *Server) handleToolsCall(ctx context.Context, req *JSONRPCRequest) error {
	var params ToolsCallParams
	paramsBytes, err := json.Marshal(req.Params)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32602, "Invalid params", nil)
	}
	if err := json.Unmarshal(paramsBytes, &params); err != nil {
		return s.protocol.WriteError(req.ID, -32602, "Invalid params", nil)
	}

	switch params.Name {
	case "run_query":
		return s.handleRunQuery(ctx, req, params)
	case "switch_connection":
		return s.handleSwitchConnection(req, params)
	case "add_connection":
		return s.handleAddConnection(req, params)
	case "remove_connection":
		return s.handleRemoveConnection(req, params)
	case "update_connection":
		return s.handleUpdateConnection(req, params)
	case "list_connections":
		return s.handleListConnections(req)
	default:
		return s.protocol.WriteError(req.ID, -32601, "Unknown tool", nil)
	}
}

func (s *Server) handleListConnections(req *JSONRPCRequest) error {
	conns := s.toolHandler.ListConnections()

	list := make([]map[string]interface{}, 0, len(conns))
	for _, c := range conns {
		list = append(list, map[string]interface{}{
			"name":        c.Name,
			"host":        c.Host,
			"description": c.Description,
			"active":      c.Active,
		})
	}

	resultJSON, err := json.Marshal(list)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, "Failed to serialize connections", nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: string(resultJSON)}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleRunQuery(ctx context.Context, req *JSONRPCRequest, params ToolsCallParams) error {
	queryArg, ok := params.Arguments["query"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid query parameter", nil)
	}

	result, err := s.toolHandler.RunQuery(ctx, queryArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Query execution failed: %v", err), nil)
	}

	resultJSON, err := json.Marshal(result)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, "Failed to serialize result", nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: string(resultJSON)}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleSwitchConnection(req *JSONRPCRequest, params ToolsCallParams) error {
	nameArg, ok := params.Arguments["name"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid name parameter", nil)
	}

	msg, err := s.toolHandler.SwitchConnection(nameArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Switch failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleAddConnection(req *JSONRPCRequest, params ToolsCallParams) error {
	nameArg, ok := params.Arguments["name"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid name parameter", nil)
	}
	hostArg, ok := params.Arguments["host"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid host parameter", nil)
	}
	descArg, _ := params.Arguments["description"].(string)

	msg, err := s.toolHandler.AddConnection(nameArg, hostArg, descArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Add failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleRemoveConnection(req *JSONRPCRequest, params ToolsCallParams) error {
	nameArg, ok := params.Arguments["name"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid name parameter", nil)
	}

	msg, err := s.toolHandler.RemoveConnection(nameArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Remove failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleUpdateConnection(req *JSONRPCRequest, params ToolsCallParams) error {
	nameArg, ok := params.Arguments["name"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid name parameter", nil)
	}
	hostArg, _ := params.Arguments["host"].(string)
	descArg, _ := params.Arguments["description"].(string)

	msg, err := s.toolHandler.UpdateConnection(nameArg, hostArg, descArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Update failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}
