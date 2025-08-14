package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	doublestar "github.com/bmatcuk/doublestar/v4"
	"github.com/joho/godotenv"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	yaml "gopkg.in/yaml.v3"
)

type Pipeline struct {
	Pipeline struct {
		Stages []struct {
			Name     string   `yaml:"name"`
			Steps    []string `yaml:"steps"`
			Parallel bool     `yaml:"parallel"`
		} `yaml:"stages"`
	} `yaml:"pipeline"`
	Steps map[string]Step `yaml:"steps"`
}

type Step struct {
	Script  string         `yaml:"script"`
	Tools   StepTools      `yaml:"tools"`
	Inputs  []string       `yaml:"inputs"`
	Outputs []string       `yaml:"outputs"`
	Caches  []StepCache    `yaml:"caches"`
	Network string         `yaml:"network"`
	Publish map[string]any `yaml:"publish"`
}

type StepTools struct {
	Image string `yaml:"image"`
}

type StepCache struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
}

type StepExecutionPlan struct {
	StepName   string            `json:"stepName"`
	Command    string            `json:"command"`
	Image      string            `json:"image,omitempty"`
	Mounts     map[string]string `json:"mounts"`
	Env        map[string]string `json:"env"`
	Network    string            `json:"network"`
	User       string            `json:"user"`
	WorkingDir string            `json:"workingDir"`
}

func main() {
	zerolog.TimeFieldFormat = zerolog.TimeFormatUnix

	root := &cobra.Command{
		Use:   "forge",
		Short: "ForgeFlow CLI",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// Configure logging
			pretty, _ := cmd.Flags().GetBool("pretty")
			if pretty {
				log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
			}
			return nil
		},
	}

	root.PersistentFlags().Bool("pretty", true, "pretty log output")

	root.AddCommand(newRunCmd())
	root.AddCommand(newEnvCmd())
	root.AddCommand(newDoctorCmd())

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func newRunCmd() *cobra.Command {
	run := &cobra.Command{Use: "run", Short: "Run pipeline units"}

	stepName := ""
	explain := false
	shell := false
	allowUnpinned := false

	step := &cobra.Command{
		Use:   "step",
		Short: "Run a single step",
		RunE: func(cmd *cobra.Command, args []string) error {
			if stepName == "" {
				return errors.New("--name is required")
			}
			pl, err := loadPipeline()
			if err != nil {
				return err
			}
			st, ok := pl.Steps[stepName]
			if !ok {
				return fmt.Errorf("step %q not found in pipeline", stepName)
			}
			env := effectiveEnv(stepName)
			sep := buildSEP(stepName, st, env)
			if !allowUnpinned {
				if err := enforcePinnedImage(sep.Image); err != nil {
					return err
				}
			}
			if explain {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(sep)
			}
			if shell {
				return fmt.Errorf("--shell not implemented yet")
			}
			if err := executeStep(sep); err != nil {
				return err
			}
			// Collect declared outputs from workspace into artifacts (in addition to anything scripts placed there)
			if err := collectDeclaredOutputs(st.Outputs, ".", filepath.Join(".forge", "artifacts")); err != nil {
				log.Warn().Err(err).Msg("collecting declared outputs failed")
			}
			if err := checksumArtifacts(filepath.Join(".forge", "artifacts")); err != nil {
				log.Warn().Err(err).Msg("artifact checksumming failed")
			}
			if err := publishArtifactsIfConfigured(st); err != nil {
				return err
			}
			return nil
		},
	}
	step.Flags().StringVar(&stepName, "name", "", "step name to run")
	step.Flags().BoolVar(&explain, "explain", false, "print the step execution plan")
	step.Flags().BoolVar(&shell, "shell", false, "open interactive shell in step env")
	step.Flags().BoolVar(&allowUnpinned, "allow-unpinned", false, "allow running without digest-pinned image")

	run.AddCommand(step)
	return run
}

func newEnvCmd() *cobra.Command {
	var forTarget string
	cmd := &cobra.Command{
		Use:   "env",
		Short: "Environment utilities",
	}
	printCmd := &cobra.Command{
		Use:   "print",
		Short: "Print effective env",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !strings.HasPrefix(forTarget, "step:") {
				return errors.New("--for must be like 'step:<name>'")
			}
			stepName := strings.TrimPrefix(forTarget, "step:")
			_ = stepName
			env := effectiveEnv(stepName)
			keys := make([]string, 0, len(env))
			for k := range env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Printf("%s=%s\n", k, maskIfSecretKey(k, env[k]))
			}
			return nil
		},
	}
	printCmd.Flags().StringVar(&forTarget, "for", "", "target to print env for (e.g., step:<name>)")
	_ = printCmd.MarkFlagRequired("for")

	cmd.AddCommand(printCmd)
	return cmd
}

func newDoctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check local prerequisites",
		RunE: func(cmd *cobra.Command, args []string) error {
			ok := true
			if _, err := exec.LookPath("docker"); err != nil {
				log.Error().Msg("Docker not found in PATH. Install Docker or Podman with Docker-compatible socket.")
				ok = false
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				c := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Version}}")
				out, err := c.CombinedOutput()
				if err != nil {
					log.Warn().Err(err).Msg("Docker detected but version check failed")
				} else {
					log.Info().Str("docker_server", strings.TrimSpace(string(out))).Msg("Docker OK")
				}
			}
			// Basic filesystem checks
			for _, p := range []string{".forge", ".forge/work", ".forge/cache", ".forge/artifacts"} {
				if err := os.MkdirAll(p, 0o755); err != nil {
					log.Error().Err(err).Str("path", p).Msg("Failed to create directory")
					ok = false
				}
			}
			if !ok {
				return errors.New("doctor found issues")
			}
			log.Info().Msg("All checks passed")
			return nil
		},
	}
	return cmd
}

func loadPipeline() (*Pipeline, error) {
	path := filepath.Join("forgeflow", "pipeline.yml")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read pipeline: %w", err)
	}
	var p Pipeline
	if err := yaml.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("parse pipeline: %w", err)
	}
	return &p, nil
}

func effectiveEnv(stepName string) map[string]string {
	// Merge: forgeflow/env.example -> .env.local -> process env (for CI)
	env := map[string]string{}
	// Load example (non-fatal)
	if m, err := godotenv.Read(filepath.Join("forgeflow", "env.example")); err == nil {
		for k, v := range m {
			env[k] = v
		}
	}
	// Load .env.local (non-fatal)
	if m, err := godotenv.Read(".env.local"); err == nil {
		for k, v := range m {
			env[k] = v
		}
	}
	// Process environment last
	for _, kv := range os.Environ() {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) == 2 {
			env[parts[0]] = parts[1]
		}
	}
	// Future: secrets providers; step-specific overlays
	_ = viper.GetString("unused")
	_ = stepName
	return env
}

func buildSEP(stepName string, s Step, env map[string]string) StepExecutionPlan {
	mounts := map[string]string{
		"/workspace": mustAbs("."),
		"/work":      mustAbs(filepath.Join(".forge", "work", stepName)),
		"/artifacts": mustAbs(filepath.Join(".forge", "artifacts")),
	}
	for _, c := range s.Caches {
		name := c.Name
		if name == "" {
			// derive from path tail
			name = filepath.Base(c.Path)
		}
		host := mustAbs(filepath.Join(".forge", "cache", name))
		mounts["/cache/"+name] = host
	}
	// Secrets dir convention
	secretsDir := filepath.Join(".forge", "secrets")
	if fi, err := os.Stat(secretsDir); err == nil && fi.IsDir() {
		mounts["/run/secrets"] = mustAbs(secretsDir)
		env["SECRETS_DIR"] = "/run/secrets"
	}

	user := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	return StepExecutionPlan{
		StepName:   stepName,
		Command:    s.Script,
		Image:      s.Tools.Image,
		Mounts:     mounts,
		Env:        env,
		Network:    firstNonEmpty(s.Network, "none"),
		User:       user,
		WorkingDir: "/workspace",
	}
}

func mustAbs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func enforcePinnedImage(image string) error {
	if strings.TrimSpace(image) == "" {
		return errors.New("tools.image is required and must be digest-pinned")
	}
	// Require @sha256:digest
	if !strings.Contains(image, "@sha256:") {
		return fmt.Errorf("image %q is not digest-pinned (@sha256: required). Pass --allow-unpinned to override.", image)
	}
	return nil
}

func executeStep(sep StepExecutionPlan) error {
	runtime := detectRuntime()
	if runtime == "" {
		return errors.New("no container runtime found (docker or podman)")
	}
	args := []string{"run", "--rm"}
	// user
	if sep.User != "" {
		args = append(args, "--user", sep.User)
	}
	// network
	if sep.Network != "" {
		args = append(args, "--network", sep.Network)
	}
	// mounts
	for containerPath, hostPath := range sep.Mounts {
		mode := "rw"
		if containerPath == "/workspace" {
			mode = "ro"
		}
		args = append(args, "-v", fmt.Sprintf("%s:%s:%s", hostPath, containerPath, mode))
	}
	// env
	for k, v := range sep.Env {
		// Mask known secrets in logs; still pass to runtime
		args = append(args, "-e", fmt.Sprintf("%s=%s", k, v))
	}
	// working dir
	args = append(args, "-w", sep.WorkingDir)
	// image
	args = append(args, sep.Image)
	// command
	// ensure script is executable inside container path
	args = append(args, "/bin/sh", "-lc", fmt.Sprintf("chmod +x %s && %s", sep.Command, sep.Command))

	log.Info().Str("runtime", runtime).Str("image", sep.Image).Str("step", sep.StepName).Msg("starting container")
	c := exec.Command(runtime, args...)
	// stream logs
	stdout, _ := c.StdoutPipe()
	stderr, _ := c.StderrPipe()
	if err := c.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	go streamPrefixed(stdout, sep.StepName)
	go streamPrefixed(stderr, sep.StepName)
	err := <-done
	if err != nil {
		return fmt.Errorf("step %s failed: %w", sep.StepName, err)
	}
	log.Info().Str("step", sep.StepName).Msg("completed")
	return nil
}

func streamPrefixed(r io.Reader, step string) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			// split by lines, but handle partials
			for _, line := range splitLines(string(buf[:n])) {
				if strings.TrimSpace(line) == "" {
					continue
				}
				log.Info().Str("step", step).Msg(line)
			}
		}
		if err != nil {
			if err == io.EOF {
				return
			}
			log.Error().Err(err).Str("step", step).Msg("log stream error")
			return
		}
	}
}

func splitLines(s string) []string {
	// Normalize CRLF and split
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return regexp.MustCompile("\n").Split(s, -1)
}

func detectRuntime() string {
	if p, err := exec.LookPath("docker"); err == nil {
		return p
	}
	if p, err := exec.LookPath("podman"); err == nil {
		return p
	}
	return ""
}

func checksumArtifacts(dir string) error {
	// Write simple index file listing artifact files relative to dir
	indexPath := filepath.Join(dir, "_index.txt")
	f, err := os.Create(indexPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasPrefix(filepath.Base(path), "_index") {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		// best-effort sha256
		sum, serr := fileSHA256(path)
		if serr != nil {
			log.Warn().Err(serr).Str("file", rel).Msg("checksum failed")
			_, _ = fmt.Fprintln(f, rel)
			return nil
		}
		_, _ = fmt.Fprintf(f, "%s  %s\n", sum, rel)
		return nil
	})
}

func fileSHA256(path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func publishArtifactsIfConfigured(st Step) error {
	s3any, ok := st.Publish["s3"]
	if !ok {
		return nil
	}
	m, ok := s3any.(map[string]any)
	if !ok {
		return errors.New("publish.s3 must be a map")
	}
	bucket, _ := m["bucket"].(string)
	prefix, _ := m["path"].(string)
	if bucket == "" {
		return errors.New("publish.s3.bucket is required")
	}
	// Lazy import: for MVP, shell out to aws CLI if present; else skip with warning
	aws, err := exec.LookPath("aws")
	if err != nil {
		log.Warn().Msg("aws CLI not found; skipping S3 publish")
		return nil
	}
	dir := filepath.Join(".forge", "artifacts")
	// sync directory
	args := []string{"s3", "cp", "--recursive", dir, fmt.Sprintf("s3://%s/%s", bucket, prefix)}
	c := exec.Command(aws, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	log.Info().Str("bucket", bucket).Str("prefix", prefix).Msg("publishing artifacts to S3")
	return c.Run()
}

func collectDeclaredOutputs(patterns []string, workspaceRoot string, artifactsDir string) error {
	if len(patterns) == 0 {
		return nil
	}
	if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
		return err
	}
	for _, pat := range patterns {
		if strings.TrimSpace(pat) == "" {
			continue
		}
		matches, err := doublestar.Glob(os.DirFS(workspaceRoot), pat)
		if err != nil {
			log.Warn().Err(err).Str("pattern", pat).Msg("glob failed")
			continue
		}
		for _, m := range matches {
			src := filepath.Join(workspaceRoot, m)
			dst := filepath.Join(artifactsDir, m)
			if err := copyFileOrDir(src, dst); err != nil {
				log.Warn().Err(err).Str("src", src).Str("dst", dst).Msg("copy failed")
			}
		}
	}
	return nil
}

func copyFileOrDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copyDir(src, dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFileOrDir(path, target)
	})
}

func maskIfSecretKey(key, value string) string {
	// Simple heuristic masking; future: use secret registry
	k := strings.ToLower(key)
	if strings.Contains(k, "secret") || strings.Contains(k, "token") || strings.Contains(k, "password") || strings.Contains(k, "key") {
		if value == "" {
			return ""
		}
		if len(value) <= 8 {
			return "********"
		}
		return value[:2] + "******" + value[len(value)-2:]
	}
	return value
}
