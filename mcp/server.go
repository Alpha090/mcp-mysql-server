package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mcp-mysql-server/logger"
	"os"
)

// QueryRunner executes SQL queries and returns results.
type QueryRunner interface {
	RunQuery(ctx context.Context, query string) (interface{}, error)
}

// Server handles MCP protocol communication.
type Server struct {
	protocol  *Protocol
	queryTool QueryRunner
	log       *logger.Logger
}

// NewServer creates a new MCP server.
func NewServer(queryTool QueryRunner, log *logger.Logger) *Server {
	return &Server{
		protocol:  NewProtocol(os.Stdin, os.Stdout, log),
		queryTool: queryTool,
		log:       log,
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

		// Skip empty requests
		if req == nil {
			continue
		}

		if err := s.handleRequest(ctx, req); err != nil {
			s.log.Error("Failed to handle request: %v", err)
			// If it's a request (has ID), send error response
			if req.ID != nil {
				_ = s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Internal error: %v", err), nil)
			}
		}
	}
}

// handleRequest processes a single JSON-RPC request.
func (s *Server) handleRequest(ctx context.Context, req *JSONRPCRequest) error {
	// Handle notifications (requests without ID) - don't send responses
	if req.ID == nil {
		switch req.Method {
		case "notifications/initialized":
			// Client is notifying us that initialization is complete
			s.log.Info("Client initialized")
			return nil
		default:
			s.log.Warn("Unknown notification method: %s", req.Method)
			return nil
		}
	}

	// Handle requests (with ID) - must send responses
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

// handleInitialize handles the initialize method.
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

// handleToolsList handles the tools/list method.
func (s *Server) handleToolsList(req *JSONRPCRequest) error {
	tools := []Tool{
		{
			Name:        "run_query",
			Description: "Execute a SQL query (SELECT, INSERT, UPDATE, DELETE) on the MySQL database",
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
	}

	result := ToolsListResult{Tools: tools}
	return s.protocol.WriteResult(req.ID, result)
}

// handleToolsCall handles the tools/call method.
func (s *Server) handleToolsCall(ctx context.Context, req *JSONRPCRequest) error {
	var params ToolsCallParams
	paramsBytes, err := json.Marshal(req.Params)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32602, "Invalid params", nil)
	}

	if err := json.Unmarshal(paramsBytes, &params); err != nil {
		return s.protocol.WriteError(req.ID, -32602, "Invalid params", nil)
	}

	if params.Name != "run_query" {
		return s.protocol.WriteError(req.ID, -32601, "Unknown tool", nil)
	}

	// Extract query from arguments
	queryArg, ok := params.Arguments["query"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid query parameter", nil)
	}

	// Execute query
	result, err := s.queryTool.RunQuery(ctx, queryArg)
	if err != nil {
		errorMsg := fmt.Sprintf("Query execution failed: %v", err)
		return s.protocol.WriteError(req.ID, -32000, errorMsg, nil)
	}

	// Format result as JSON string
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, "Failed to serialize result", nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{
			{
				Type: "text",
				Text: string(resultJSON),
			},
		},
	}

	return s.protocol.WriteResult(req.ID, callResult)
}
