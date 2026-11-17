package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/duxweb/aula/internal/project"
	"github.com/duxweb/aula/market"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("Usage: aula gen module <name> | module <list|add|remove|eject> [name] | plugin <build|keygen>")
		return nil
	}
	p, err := project.Open(".")
	if err != nil {
		return err
	}
	if len(args) >= 2 && args[0] == "plugin" {
		return pluginCommand(ctx, p, args[1:])
	}
	if len(args) == 3 && args[0] == "gen" && args[1] == "module" {
		return p.Generate(ctx, args[2])
	}
	if len(args) < 2 || args[0] != "module" {
		return errors.New("aula: unknown command; run aula --help")
	}
	switch args[1] {
	case "list":
		items, err := p.Modules()
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(items)
	case "remove", "eject":
		if len(args) != 3 {
			return errors.New("aula: a module name is required")
		}
		if args[1] == "remove" {
			return p.Remove(ctx, args[2])
		}
		return p.Eject(ctx, args[2])
	case "add":
		flags := flag.NewFlagSet("module add", flag.ContinueOnError)
		market := flags.String("market", os.Getenv("AULA_MODULE_MARKET"), "Module index URL or local JSON file")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("aula: specify one module name")
		}
		items, err := moduleCatalog(ctx, *market)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.Name == flags.Arg(0) {
				return p.Add(ctx, item)
			}
		}
		return fmt.Errorf("aula: module %s is not in the selected index", flags.Arg(0))
	default:
		return errors.New("aula: unknown module command")
	}
}

func pluginCommand(ctx context.Context, p *project.Project, args []string) error {
	flags := flag.NewFlagSet("plugin "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "keygen":
		output := flags.String("out", ".aula/signing.key", "Private signing-key file")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		target := *output
		if !filepath.IsAbs(target) {
			target = filepath.Join(p.Root, target)
		}
		return project.GenerateSigningKey(target)
	case "build":
		options := project.PluginBuildOptions{}
		flags.StringVar(&options.Output, "out", "", "Output package directory")
		flags.StringVar(&options.Version, "version", "v0.1.0", "Plugin version")
		flags.StringVar(&options.OS, "os", "", "Target operating system")
		flags.StringVar(&options.Arch, "arch", "", "Target architecture")
		flags.StringVar(&options.Key, "key", os.Getenv("AULA_PLUGIN_SIGNING_KEY"), "Private signing-key file")
		parse := args[1:]
		if len(parse) > 0 && parse[0] != "" && parse[0][0] != '-' {
			options.Directory = parse[0]
			parse = parse[1:]
		}
		if err := flags.Parse(parse); err != nil {
			return err
		}
		if options.Directory == "" && flags.NArg() == 1 {
			options.Directory = flags.Arg(0)
		}
		if options.Directory == "" {
			return errors.New("aula: specify the module directory")
		}
		output, err := p.BuildPlugin(ctx, options)
		if err == nil {
			fmt.Println(output)
		}
		return err
	default:
		return errors.New("aula: unknown plugin command")
	}
}

func moduleCatalog(ctx context.Context, location string) ([]project.Module, error) {
	entries, err := market.Load(ctx, location)
	if err != nil {
		return nil, err
	}
	items := make([]project.Module, 0, len(entries))
	for _, entry := range entries {
		items = append(items, project.Module{Name: entry.Name, Path: entry.Path, Version: entry.Version})
	}
	return items, nil
}
