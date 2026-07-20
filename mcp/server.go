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
	RunQuery(ctx context.Context, query, connection string) (interface{}, error)
	TestConnection(ctx context.Context, connection string) (interface{}, error)
	AddConnection(name, host, description, credential string) (string, error)
	RemoveConnection(name string) (string, error)
	UpdateConnection(name, host, description, credential string) (string, error)
	ListConnections() []tools.ConnectionInfo
	AddCredential(name, user, password string) (string, error)
	RemoveCredential(name string) (string, error)
	ListCredentials() []tools.CredentialInfo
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

	creds := s.toolHandler.ListCredentials()
	credNames := make([]interface{}, len(creds))
	var credParts []string
	for i, c := range creds {
		credNames[i] = c.Name
		label := c.Name
		if c.User != "" {
			label += fmt.Sprintf(" (user: %s)", c.User)
		}
		if c.IsDefault {
			label += " [DEFAULT]"
		}
		credParts = append(credParts, label)
	}
	credListDesc := strings.Join(credParts, ", ")

	toolsList := []Tool{
		{
			Name:        "run_query",
			Description: fmt.Sprintf("Execute a SQL query on a MySQL connection. Optionally pass 'connection' to target a specific one; if omitted, the last-used connection is reused (or the only one, if a single connection is configured). Available connections: %s", connListDesc),
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"query": map[string]interface{}{
						"type":        "string",
						"description": "The SQL query to execute",
					},
					"connection": map[string]interface{}{
						"type":        "string",
						"description": "Name of the connection to run the query against. Omit to reuse the last-used connection.",
						"enum":        connNames,
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "test_connection",
			Description: fmt.Sprintf("Test connectivity for a MySQL connection without running a query: establishes the SSH tunnel and database connection, performs a round-trip, and reports the MySQL server version on success. On failure the error indicates whether the SSH tunnel or the database connection is at fault. Optionally pass 'connection'; if omitted, the last-used connection is used (or the only one, if a single connection is configured). Available connections: %s", connListDesc),
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"connection": map[string]interface{}{
						"type":        "string",
						"description": "Name of the connection to test. Omit to reuse the last-used connection.",
						"enum":        connNames,
					},
				},
			},
		},
		{
			Name:        "add_connection",
			Description: fmt.Sprintf("Add a new MySQL connection. Provide a unique name and host IP, an optional description, and an optional credential set to authenticate with (defaults to 'default'). Available credentials: %s", credListDesc),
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
					"credential": map[string]interface{}{
						"type":        "string",
						"description": "Optional credential set name to authenticate with. Omit to use the 'default' set.",
						"enum":        credNames,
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
			Description: fmt.Sprintf("Update the host, description, and/or credential of an existing MySQL connection. Provide at least one of host, description, or credential. Available connections: %s. Available credentials: %s", connListDesc, credListDesc),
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
					"credential": map[string]interface{}{
						"type":        "string",
						"description": "Credential set to authenticate with (optional). Use 'default' for the config-seeded set.",
						"enum":        credNames,
					},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "list_connections",
			Description: "List all configured MySQL connections with their host, description, credential set, and which one is active.",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "add_credential",
			Description: "Create a named MySQL credential set (username + password) that connections can attach to. The password is stored in the macOS keychain; only the name and username are written to disk. Attach it with add_connection/update_connection's 'credential' argument.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Unique name for the credential set (cannot be 'default')",
					},
					"user": map[string]interface{}{
						"type":        "string",
						"description": "MySQL username",
					},
					"password": map[string]interface{}{
						"type":        "string",
						"description": "MySQL password (stored in the macOS keychain, never on disk)",
					},
				},
				"required": []string{"name", "user", "password"},
			},
		},
		{
			Name:        "list_credentials",
			Description: fmt.Sprintf("List all credential sets (the config-seeded 'default' plus any created at runtime) with their usernames. Passwords are never returned. Available: %s", credListDesc),
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "remove_credential",
			Description: fmt.Sprintf("Remove a named credential set and delete its keychain password. The 'default' set cannot be removed. Available: %s", credListDesc),
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Name of the credential set to remove",
						"enum":        credNames,
					},
				},
				"required": []string{"name"},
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
	case "test_connection":
		return s.handleTestConnection(ctx, req, params)
	case "add_connection":
		return s.handleAddConnection(req, params)
	case "remove_connection":
		return s.handleRemoveConnection(req, params)
	case "update_connection":
		return s.handleUpdateConnection(req, params)
	case "list_connections":
		return s.handleListConnections(req)
	case "add_credential":
		return s.handleAddCredential(req, params)
	case "remove_credential":
		return s.handleRemoveCredential(req, params)
	case "list_credentials":
		return s.handleListCredentials(req)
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
			"credential":  c.Credential,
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
	connArg, _ := params.Arguments["connection"].(string)

	result, err := s.toolHandler.RunQuery(ctx, queryArg, connArg)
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

func (s *Server) handleTestConnection(ctx context.Context, req *JSONRPCRequest, params ToolsCallParams) error {
	connArg, _ := params.Arguments["connection"].(string)

	result, err := s.toolHandler.TestConnection(ctx, connArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Connection test failed: %v", err), nil)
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
	credArg, _ := params.Arguments["credential"].(string)

	msg, err := s.toolHandler.AddConnection(nameArg, hostArg, descArg, credArg)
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
	credArg, _ := params.Arguments["credential"].(string)

	msg, err := s.toolHandler.UpdateConnection(nameArg, hostArg, descArg, credArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Update failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleAddCredential(req *JSONRPCRequest, params ToolsCallParams) error {
	nameArg, ok := params.Arguments["name"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid name parameter", nil)
	}
	userArg, ok := params.Arguments["user"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid user parameter", nil)
	}
	passArg, ok := params.Arguments["password"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid password parameter", nil)
	}

	msg, err := s.toolHandler.AddCredential(nameArg, userArg, passArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Add credential failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleRemoveCredential(req *JSONRPCRequest, params ToolsCallParams) error {
	nameArg, ok := params.Arguments["name"].(string)
	if !ok {
		return s.protocol.WriteError(req.ID, -32602, "Missing or invalid name parameter", nil)
	}

	msg, err := s.toolHandler.RemoveCredential(nameArg)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, fmt.Sprintf("Remove credential failed: %v", err), nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: msg}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}

func (s *Server) handleListCredentials(req *JSONRPCRequest) error {
	creds := s.toolHandler.ListCredentials()

	list := make([]map[string]interface{}, 0, len(creds))
	for _, c := range creds {
		list = append(list, map[string]interface{}{
			"name":       c.Name,
			"user":       c.User,
			"is_default": c.IsDefault,
		})
	}

	resultJSON, err := json.Marshal(list)
	if err != nil {
		return s.protocol.WriteError(req.ID, -32000, "Failed to serialize credentials", nil)
	}

	callResult := ToolsCallResult{
		Content: []Content{{Type: "text", Text: string(resultJSON)}},
	}
	return s.protocol.WriteResult(req.ID, callResult)
}
