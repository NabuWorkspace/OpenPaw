-- The user's own MCP servers (from ~/.claude.json) each agent is connected to,
-- as a JSON array of names. NULL = the preset default for that agent.
ALTER TABLE agent_roles ADD COLUMN mcp_servers TEXT;
