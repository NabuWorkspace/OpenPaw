package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	llm "github.com/openpaw/openpaw/internal/llm"
)

// Images are made by the user's own Codex or Antigravity, never an API key.
// Codex goes first: its image tool saves exactly where it is told. Claude Code
// has no image model, so it is not in the list.
var imageEngines = []string{llm.ProviderCodex, llm.ProviderAntigravity}

// imageEngine returns the first installed, signed-in engine that can draw.
func (m *Manager) imageEngine() llm.Provider {
	if m.Providers == nil {
		return nil
	}
	for _, name := range imageEngines {
		if p := m.Providers.Get(name); p != nil && p.IsConfigured() {
			return p
		}
	}
	return nil
}

// GeneratedImagesDir holds every image the team makes.
func GeneratedImagesDir(dataDir string) string {
	return filepath.Join(dataDir, "generated-images")
}

func BuildImageToolDefs() []llm.ToolDef {
	params, _ := json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"prompt": map[string]interface{}{
				"type":        "string",
				"description": "What the image should show: subject, style, colours, framing. Be specific.",
			},
		},
		"required": []string{"prompt"},
	})
	return []llm.ToolDef{{Type: "function", Function: llm.FunctionDef{
		Name: "generate_image",
		Description: "Make an image from a description, using the user's Codex or Antigravity. " +
			"The image appears in the chat under your reply on its own; just say what you made.",
		Parameters: params,
	}}}
}

func buildImagePromptSection() string {
	return "## Images\n\nWhen the user asks for an image, picture, icon or illustration, call `generate_image`. " +
		"It shows up in the chat by itself, so don't paste the file path."
}

func (m *Manager) handleGenerateImage() llm.ToolHandler {
	return func(ctx context.Context, _ string, input json.RawMessage) llm.ToolResult {
		var in struct {
			Prompt string `json:"prompt"`
		}
		if err := json.Unmarshal(input, &in); err != nil || strings.TrimSpace(in.Prompt) == "" {
			return llm.ToolResult{Output: "prompt is required", IsError: true}
		}
		engine := m.imageEngine()
		if engine == nil {
			return llm.ToolResult{Output: "Image generation needs Codex or Antigravity installed and signed in on this computer.", IsError: true}
		}

		path, err := m.generateImage(ctx, engine, in.Prompt)
		if err != nil {
			return llm.ToolResult{Output: fmt.Sprintf("Couldn't make the image with %s: %v", engine.Name(), err), IsError: true}
		}
		m.db.LogAudit("agent", "image_generated", "agent", "image", filepath.Base(path), engine.Name())
		return llm.ToolResult{Output: "Image saved: " + path, ImageURL: path}
	}
}

// generateImage runs one turn of the engine in a scratch folder and returns the
// saved image path.
func (m *Manager) generateImage(ctx context.Context, engine llm.Provider, prompt string) (string, error) {
	outDir := GeneratedImagesDir(m.DataDir)
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", err
	}
	target := filepath.Join(outDir, uuid.New().String()+".png")
	start := time.Now()

	instruction := fmt.Sprintf("Use your image generation tool to create this image:\n\n%s\n\n"+
		"Save the final image as %s. Reply with only the saved path.", prompt, target)
	_, err := engine.RunAgentLoop(llm.WithNested(ctx), llm.AgentConfig{
		System:       "You make one image and save it. Don't ask questions or do anything else.",
		WorkDir:      outDir,
		WorkspaceDir: outDir,
		SandboxPaths: []string{outDir},
		MaxTurns:     6,
	}, instruction)
	if err != nil {
		return "", err
	}
	if fileExists(target) {
		return target, nil
	}

	// The engine may leave the image in its own folder when its sandbox
	// blocks the copy; take the newest one it made during this run.
	home, _ := os.UserHomeDir()
	for _, dir := range []string{outDir, filepath.Join(home, ".codex", "generated_images"), filepath.Join(home, ".gemini", "antigravity")} {
		if src := newestImageSince(dir, start); src != "" {
			if err := copyFile(src, target); err != nil {
				return "", err
			}
			return target, nil
		}
	}
	return "", fmt.Errorf("no image was produced")
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Size() > 0
}

func newestImageSince(root string, since time.Time) string {
	var best string
	var bestT time.Time
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".png", ".jpg", ".jpeg", ".webp":
		default:
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(since) && info.ModTime().After(bestT) {
			best, bestT = p, info.ModTime()
		}
		return nil
	})
	return best
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
