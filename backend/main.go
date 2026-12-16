package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"sync"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

const (
	pluginID               = "io.github.xiaoxiaolin.plumelog"
	pluginVersion          = "0.3.6"
	connectionProviderID   = pluginID + ".connection"
	connectionDatabaseType = "plumelog"
)

type plugin struct {
	mutex   sync.RWMutex
	clients map[string]*plumeClient
}

func (p *plugin) Handle(
	_ dbxpluginsdk.RequestContext,
	method string,
	params json.RawMessage,
	_ *dbxpluginsdk.Emitter,
) (any, *dbxpluginsdk.PluginError) {
	values, pluginError := decodeParams(params)
	if pluginError != nil {
		return nil, pluginError
	}

	switch method {
	case "connection/test":
		return p.testConnection(values)
	case "connection/connect":
		return p.connect(values)
	case "connection/disconnect":
		return p.disconnect(values)
	case "plumelog/ping":
		return map[string]any{
			"ok":           true,
			"plugin":       pluginID,
			"language":     "go",
			"connectionId": stringValue(values["connectionId"]),
		}, nil
	case "plumelog/status":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.status(ctx)
		})
	case "plumelog/search":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.search(ctx, values)
		})
	case "plumelog/trace":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.trace(ctx, values)
		})
	case "plumelog/apps":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.apps(ctx, values)
		})
	case "plumelog/extendFields":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.extendFields(ctx, values)
		})
	case "plumelog/extendAdd":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.extendAdd(ctx, values)
		})
	case "plumelog/extendDelete":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.extendDelete(ctx, values)
		})
	case "plumelog/alarms":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.alarms(ctx)
		})
	case "plumelog/alarmSave":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.alarmSave(ctx, values)
		})
	case "plumelog/alarmSetStatus":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.alarmSetStatus(ctx, values)
		})
	case "plumelog/alarmDelete":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.alarmDelete(ctx, values)
		})
	case "plumelog/indexInfo":
		return p.withClient(values, func(client *plumeClient) (any, error) {
			ctx, cancel := requestContext(queryTimeout)
			defer cancel()
			return client.indexInfo(ctx, values)
		})
	case "mcp/tools":
		return mcpToolsResult(), nil
	case "mcp/call":
		return p.callMCPTool(values)
	default:
		return nil, dbxpluginsdk.MethodNotFound(method)
	}
}

func (p *plugin) testConnection(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	if pluginError := requireProvider(values); pluginError != nil {
		return nil, pluginError
	}
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		return nil, pluginError
	}
	client, err := newPlumeClient(configuration)
	if err != nil {
		return nil, remoteError(err.Error())
	}
	ctx, cancel := requestContext(client.connectTimeout())
	defer cancel()
	runModel, err := client.checkConnection(ctx)
	if err != nil {
		return nil, remoteError(err.Error())
	}
	message := "PlumeLog connection succeeded"
	if runModel != "" {
		message += " (run model: " + runModel + ")"
	}
	return map[string]any{"success": true, "message": message, "runModel": runModel}, nil
}

func (p *plugin) connect(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	if pluginError := requireProvider(values); pluginError != nil {
		return nil, pluginError
	}
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		return nil, pluginError
	}
	client, err := newPlumeClient(configuration)
	if err != nil {
		return nil, remoteError(err.Error())
	}
	ctx, cancel := requestContext(client.connectTimeout())
	defer cancel()
	runModel, err := client.checkConnection(ctx)
	if err != nil {
		return nil, remoteError(err.Error())
	}
	p.mutex.Lock()
	p.clients[configuration.id] = client
	p.mutex.Unlock()
	return map[string]any{"success": true, "runModel": runModel}, nil
}

func (p *plugin) disconnect(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		// Disconnect should still succeed when the saved payload is no longer
		// parseable; tearing down the session must never strand a sidecar.
		connectionID, idError := requireConnectionID(values)
		if idError != nil {
			return nil, pluginError
		}
		p.mutex.Lock()
		delete(p.clients, connectionID)
		p.mutex.Unlock()
		return map[string]any{"success": true}, nil
	}
	p.mutex.Lock()
	delete(p.clients, configuration.id)
	p.mutex.Unlock()
	return map[string]any{"success": true}, nil
}

func (p *plugin) withClient(
	values map[string]any,
	operation func(*plumeClient) (any, error),
) (any, *dbxpluginsdk.PluginError) {
	connectionID, pluginError := requireConnectionID(values)
	if pluginError != nil {
		return nil, pluginError
	}
	p.mutex.RLock()
	client := p.clients[connectionID]
	p.mutex.RUnlock()
	if client == nil {
		return nil, remoteError("PlumeLog connection is not open")
	}
	result, err := operation(client)
	if err != nil {
		var requestErr *requestError
		if errors.As(err, &requestErr) {
			return nil, requestErr.pluginError
		}
		return nil, remoteError(err.Error())
	}
	return result, nil
}

func decodeParams(params json.RawMessage) (map[string]any, *dbxpluginsdk.PluginError) {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var values map[string]any
	if err := decoder.Decode(&values); err != nil || values == nil {
		return nil, invalidParams("Invalid request parameters")
	}
	return values, nil
}

func main() {
	metadata := dbxpluginsdk.Metadata{
		ID:           pluginID,
		Version:      pluginVersion,
		Capabilities: []string{"connections"},
	}
	handler := &plugin{clients: map[string]*plumeClient{}}
	server := dbxpluginsdk.NewServer(metadata, handler)
	if err := server.Serve(); err != nil {
		log.Fatal("DBX PlumeLog sidecar stopped: ", err)
	}
}
