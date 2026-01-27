package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"mcp-mysql-server/logger"
)

// Protocol handles JSON-RPC 2.0 communication over stdio.
type Protocol struct {
	decoder *json.Decoder
	encoder *json.Encoder
	log     *logger.Logger
}

// NewProtocol creates a new protocol handler.
func NewProtocol(input io.Reader, output io.Writer, log *logger.Logger) *Protocol {
	return &Protocol{
		decoder: json.NewDecoder(input),
		encoder: json.NewEncoder(output),
		log:     log,
	}
}

// ReadRequest reads a JSON-RPC request from input.
func (p *Protocol) ReadRequest() (*JSONRPCRequest, error) {
	var req JSONRPCRequest
	if err := p.decoder.Decode(&req); err != nil {
		return nil, err
	}

	// Validate required fields
	if req.JSONRPC != "2.0" {
		return nil, fmt.Errorf("invalid jsonrpc version: %s", req.JSONRPC)
	}
	if req.Method == "" {
		return nil, fmt.Errorf("missing method field")
	}

	return &req, nil
}

// WriteResponse writes a JSON-RPC response to output.
func (p *Protocol) WriteResponse(resp *JSONRPCResponse) error {
	return p.encoder.Encode(resp)
}

// WriteError writes an error response.
func (p *Protocol) WriteError(id interface{}, code int, message string, data interface{}) error {
	resp := &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &RPCError{
			Code:    code,
			Message: message,
			Data:    data,
		},
	}
	return p.WriteResponse(resp)
}

// WriteResult writes a successful response.
func (p *Protocol) WriteResult(id interface{}, result interface{}) error {
	resp := &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
	return p.WriteResponse(resp)
}
