package main

import (
	"slices"
	"strings"
)

// CmdRm removes deps from the project's caches, packages from the project, or
// classes, hidden directories or defines from a package; one of these per run. Every removal is confirmed
// first.
type CmdRm struct {
	Path            string   `arg:"positional" help:"the package to remove classes, hidden directories or defines from"`
	Bind            []string `arg:"--bind" placeholder:"NAME" help:"remove these Godot C++ bindings"`
	BindAll         bool     `arg:"--bind-all" help:"remove all Godot C++ bindings"`
	BindCheckedIn   bool     `arg:"--bind-checked-in" help:"remove all checked in Godot C++ bindings"`
	BindEphemeral   bool     `arg:"--bind-ephemeral" help:"remove all ephemeral Godot C++ bindings"`
	BindUnused      bool     `arg:"--bind-unused" help:"remove all Godot C++ bindings that no package uses"`
	Spec            []string `arg:"--spec" placeholder:"NAME" help:"remove these Godot API specs"`
	SpecAll         bool     `arg:"--spec-all" help:"remove all Godot API specs"`
	SpecCheckedIn   bool     `arg:"--spec-checked-in" help:"remove all checked in Godot API specs"`
	SpecEphemeral   bool     `arg:"--spec-ephemeral" help:"remove all ephemeral Godot API specs"`
	SpecUnused      bool     `arg:"--spec-unused" help:"remove all Godot API specs that no package uses"`
	Engine          []string `arg:"--engine" placeholder:"NAME" help:"remove these Godot engines"`
	EngineAll       bool     `arg:"--engine-all" help:"remove all Godot engines"`
	EngineCheckedIn bool     `arg:"--engine-checked-in" help:"remove all checked in Godot engines"`
	EngineEphemeral bool     `arg:"--engine-ephemeral" help:"remove all ephemeral Godot engines"`
	EngineUnused    bool     `arg:"--engine-unused" help:"remove all Godot engines that no package uses"`
	DepAll          bool     `arg:"--dep-all" help:"remove all dependencies of all kinds"`
	DepCheckedIn    bool     `arg:"--dep-checked-in" help:"remove all checked in dependencies of all kinds"`
	DepEphemeral    bool     `arg:"--dep-ephemeral" help:"remove all ephemeral dependencies of all kinds"`
	DepUnused       bool     `arg:"--dep-unused" help:"remove all dependencies of all kinds that no package uses"`
	Pkg             []string `arg:"--pkg" placeholder:"PATH" help:"remove the packages at these paths"`
	PkgAll          bool     `arg:"--pkg-all" help:"remove all packages"`
	Dir             bool     `arg:"--dir" help:"delete the package directories with everything inside, instead of just the GD++ files"`
	Class           []string `arg:"--class" placeholder:"NAME" help:"remove these classes from the package"`
	ClassAll        bool     `arg:"--class-all" help:"remove all classes from the package"`
	Hide            []string `arg:"--hide" placeholder:"DIR" help:"stop hiding these directories of the package from Godot, deleting their .gdignore files"`
	HideAll         bool     `arg:"--hide-all" help:"stop hiding all directories of the package from Godot"`
	Define          []string `arg:"--define" placeholder:"NAME" help:"remove these defines from the package"`
	DefineAll       bool     `arg:"--define-all" help:"remove all defines from the package"`
}

// rmKind is what to remove of one kind of dep: the named deps, or with no
// names, all deps, or only those no package uses; either way only their
// checked in and/or ephemeral copies.
type rmKind struct {
	names                        []string
	checkedIn, ephemeral, unused bool
	cache                        ProjectDepCache
	used                         []string // the deps packages use, with unused
}

// paths returns the copies of the dep that k removes.
func (k rmKind) paths(name string) (paths []Path) {
	if k.unused && slices.Contains(k.used, name) {
		return nil
	}
	if k.checkedIn && k.cache.IsCheckedIn(name) {
		paths = append(paths, k.cache.CheckedInDir.Cd(name))
	}
	if k.ephemeral && k.cache.IsEphemeral(name) {
		paths = append(paths, k.cache.EphemeralDir.Cd(name))
	}
	if k.cache.Name == "engine" && len(paths) > 0 && engineBuildDir(k.cache, name).IsDir() {
		paths = append(paths, engineBuildDir(k.cache, name)) // Its compiled copy goes with it.
	}
	return paths
}

// rmGroup describes a group of deps in prompts, e.g. "ephemeral Godot engines".
func rmGroup(k rmKind, plural string) string {
	switch {
	case k.unused:
		return "unused " + plural
	case !k.ephemeral:
		return "checked in " + plural
	case !k.checkedIn:
		return "ephemeral " + plural
	}
	return plural
}

func (c *CmdRm) Run() {
	kinds := c.validate()
	if len(c.Class) > 0 || c.ClassAll {
		c.removeClasses(ParsePath(c.Path))
		return
	}
	if len(c.Hide) > 0 || c.HideAll {
		c.removeHidden(ParsePath(c.Path))
		return
	}
	if len(c.Define) > 0 || c.DefineAll {
		c.removeDefines(ParsePath(c.Path))
		return
	}
	p := LoadProject(Cwd())
	var pkgs []Package
	if slices.ContainsFunc(kinds, func(k rmKind) bool { return k.unused }) {
		pkgs = p.ListPackages()
	}
	for i := range kinds {
		k := &kinds[i]
		k.cache = p.Caches[i]
		for _, pkg := range pkgs {
			if name, ok := pkg.Config.Dep(k.cache.Name); ok {
				k.used = append(k.used, name)
			}
		}
		for _, name := range k.names {
			k.cache.GetPath(name) // asserts it exists, before any prompt
		}
	}
	roots := c.packageRoots(p)

	// Confirm everything before removing anything, so a "no" changes nothing.
	// Deps chosen by a group option are confirmed once per group.
	depGroup := c.DepAll || c.DepCheckedIn || c.DepEphemeral || c.DepUnused
	var deps []Path
	for _, k := range kinds {
		for _, name := range k.names {
			Confirm("Remove the %s %s?", k.cache.Desc, name)
			deps = append(deps, k.paths(name)...)
		}
		if len(k.names) == 0 && (k.checkedIn || k.ephemeral) {
			var group []Path
			for _, name := range k.cache.Ls() {
				group = append(group, k.paths(name)...)
			}
			if len(group) > 0 && !depGroup {
				Confirm("Remove all %s?", rmGroup(k, k.cache.Plural))
			}
			deps = append(deps, group...)
		}
	}
	if len(deps) == 0 && len(roots) == 0 {
		LogWarn("Nothing to remove.")
		return
	}
	if depGroup && len(deps) > 0 {
		Confirm("Remove all %s?", rmGroup(kinds[0], "dependencies"))
	}
	if c.PkgAll && len(roots) > 0 {
		var names []string
		for _, root := range roots {
			names = append(names, root.ToString())
		}
		c.confirmPackages("all packages "+strings.Join(names, ", "), true)
	} else {
		for _, root := range roots {
			c.confirmPackages("the package "+root.ToString(), false)
		}
	}

	for _, dep := range deps {
		rmPath(dep)
	}
	// A nested package's path extends its parent's, so sorting in reverse
	// removes it first, before --dir deletes its parent.
	slices.SortFunc(roots, func(a, b Path) int { return strings.Compare(b.GetOsPath(), a.GetOsPath()) })
	for _, root := range roots {
		c.removePackage(root)
	}
	p.RemoveEmptyCacheDirs()
	LogInfo("Success!")
}

// confirmPackages asks to remove the packages described by what, stressing
// it if --dir deletes their directories.
func (c *CmdRm) confirmPackages(what string, plural bool) {
	suffix := ""
	if c.Dir {
		dirs := "its whole directory"
		if plural {
			dirs = "their whole directories"
		}
		suffix = " " + Styled("and delete "+dirs, Bold, Blink, Red)
	}
	Confirm("Remove %s%s?", what, suffix)
}

// validate asserts the arguments make sense together, and returns what to
// remove of each kind of dep, without the caches.
func (c *CmdRm) validate() []rmKind {
	classes := len(c.Class) > 0 || c.ClassAll
	hidden := len(c.Hide) > 0 || c.HideAll
	defines := len(c.Define) > 0 || c.DefineAll
	if c.Path != "" && !classes && !hidden && !defines {
		LogFatal("Invalid arguments: the syntax for removing a package is `gd++ rm --pkg %s`.", c.Path)
	}
	Assert(c.Path != "" || !classes && !hidden && !defines, "Invalid arguments: --class, --class-all, --hide, --hide-all, --define and --define-all require a package path.")
	Assert(len(c.Class) == 0 || !c.ClassAll, "Invalid arguments: --class and --class-all cannot be used together.")
	Assert(len(c.Hide) == 0 || !c.HideAll, "Invalid arguments: --hide and --hide-all cannot be used together.")
	Assert(len(c.Define) == 0 || !c.DefineAll, "Invalid arguments: --define and --define-all cannot be used together.")
	kinds := []rmKind{ // in the order of depKinds
		{names: c.Bind, checkedIn: c.BindAll || c.BindCheckedIn, ephemeral: c.BindAll || c.BindEphemeral, unused: c.BindUnused},
		{names: c.Spec, checkedIn: c.SpecAll || c.SpecCheckedIn, ephemeral: c.SpecAll || c.SpecEphemeral, unused: c.SpecUnused},
		{names: c.Engine, checkedIn: c.EngineAll || c.EngineCheckedIn, ephemeral: c.EngineAll || c.EngineEphemeral, unused: c.EngineUnused},
	}
	counts := []int{
		countTrue(len(c.Bind) > 0, c.BindAll, c.BindCheckedIn, c.BindEphemeral, c.BindUnused),
		countTrue(len(c.Spec) > 0, c.SpecAll, c.SpecCheckedIn, c.SpecEphemeral, c.SpecUnused),
		countTrue(len(c.Engine) > 0, c.EngineAll, c.EngineCheckedIn, c.EngineEphemeral, c.EngineUnused),
	}
	depFlags := countTrue(c.DepAll, c.DepCheckedIn, c.DepEphemeral, c.DepUnused)
	Assert(depFlags <= 1, "Invalid arguments: only one of --dep-all, --dep-checked-in, --dep-ephemeral and --dep-unused can be used.")
	Assert(depFlags == 0 || counts[0]+counts[1]+counts[2] == 0, "Invalid arguments: --dep options cannot be used with --bind, --spec or --engine options.")
	for i := range kinds {
		k, flag := &kinds[i], depKinds[i].Name
		Assert(counts[i] <= 1, "Invalid arguments: only one of --%s, --%s-all, --%s-checked-in, --%s-ephemeral and --%s-unused can be used.", flag, flag, flag, flag, flag)
		for _, name := range k.names {
			assertDepName(name)
		}
		k.names = uniqueSorted(k.names, compareDepNames) // so each is confirmed once
		k.unused = k.unused || c.DepUnused
		if len(k.names) > 0 || k.unused {
			k.checkedIn, k.ephemeral = true, true
		}
		k.checkedIn = k.checkedIn || c.DepAll || c.DepCheckedIn
		k.ephemeral = k.ephemeral || c.DepAll || c.DepEphemeral
	}
	Assert(len(c.Pkg) == 0 || !c.PkgAll, "Invalid arguments: --pkg and --pkg-all cannot be used together.")
	Assert(!c.Dir || len(c.Pkg) > 0 || c.PkgAll, "Invalid arguments: --dir can only be used with --pkg or --pkg-all.")
	switch n := countTrue(slices.Max(counts) > 0 || depFlags > 0, len(c.Pkg) > 0 || c.PkgAll, classes, hidden, defines); {
	case n == 0:
		LogFatal("Invalid arguments: a --bind, --spec, --engine, --dep, --pkg, --class, --hide or --define option is required.")
	case n > 1:
		LogFatal("Invalid arguments: dependencies, packages, classes, hidden directories and defines cannot be removed in the same run.")
	}
	return kinds
}

// packageRoots returns the roots of the packages to remove.
func (c *CmdRm) packageRoots(p Project) []Path {
	var roots []Path
	if c.PkgAll {
		for _, pkg := range p.ListPackages() {
			roots = append(roots, pkg.Root)
		}
	}
	for _, s := range c.Pkg {
		root := ParsePath(s)
		Assert(root.IsPackageRoot(), "There is no GD++ package at %s.", root.ToString())
		projectRoot, _ := GetProjectRootMaybe(root)
		Assert(projectRoot == p.Root, "The package %s is not in this project.", s)
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	for _, root := range roots {
		Assert(!c.Dir || root != p.Root, "Invalid arguments: --dir cannot delete the project root.")
	}
	return roots
}

// removeClasses removes the classes given by --class or --class-all from the
// package at root.
func (c *CmdRm) removeClasses(root Path) {
	config := LoadPackageAt(root).Config
	names := uniqueSorted(c.Class, strings.Compare) // so each is confirmed once
	for _, name := range names {
		// A class in both the config and GD++ clashes, and removing it from the config fixes that.
		if !slices.ContainsFunc(config.Classes, func(k PackageClass) bool { return k.Name == name }) {
			assertNotGdppClass(root, name)
			LogFatal("There is no class %s in %s.", name, root.ToString())
		}
	}
	for _, name := range names {
		Confirm("Remove the class %s from %s?", name, root.ToString())
	}
	if c.ClassAll {
		for _, class := range config.Classes {
			names = append(names, class.Name)
		}
		if len(names) == 0 {
			LogWarn("Nothing to remove.")
			return
		}
		Confirm("Remove all classes %s from %s?", strings.Join(names, ", "), root.ToString())
	}
	config.Classes = slices.DeleteFunc(config.Classes, func(k PackageClass) bool { return slices.Contains(names, k.Name) })
	root.Cd(packageFileName).WriteString(config.Encode())
	for _, name := range names {
		LogInfo("Removed the class %s.", name)
	}
	LogInfo("Success!")
}

// removeHidden removes the directories given by --hide or --hide-all from
// the package's hidden directories, and deletes their .gdignore files.
func (c *CmdRm) removeHidden(root Path) {
	pkg := LoadPackageAt(root)
	var dirs []string
	for _, s := range c.Hide {
		d := hiddenDir(s)
		Assert(d != "", "Invalid arguments: %s is not a directory inside the package.", s)
		Assert(slices.Contains(pkg.Config.Hidden, d), "Directory %s is not hidden in %s.", root.Cd(d).ToString(), root.ToString())
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	slices.Sort(dirs) // so each is confirmed once, in order
	for _, d := range dirs {
		Confirm("Stop hiding %s from Godot?", root.Cd(d).ToString())
	}
	if c.HideAll {
		dirs = pkg.Config.Hidden
		if len(dirs) == 0 {
			LogWarn("Nothing to remove.")
			return
		}
		var names []string
		for _, dir := range pkg.HiddenDirs() {
			names = append(names, dir.ToString())
		}
		Confirm("Stop hiding all directories %s from Godot?", strings.Join(names, ", "))
	}
	pkg.Config.Hidden = slices.DeleteFunc(slices.Clone(pkg.Config.Hidden), func(d string) bool { return slices.Contains(dirs, d) })
	root.Cd(packageFileName).WriteString(pkg.Config.Encode())
	for _, d := range dirs {
		dir := root.Cd(d)
		LogInfo("Stopped hiding %s.", dir.ToString())
		if ignore := dir.Cd(gdignoreFileName); ignore.IsFile() {
			rmPath(ignore)
		}
	}
	LogInfo("Success!")
}

// removePackage deletes the package's directory with --dir; otherwise just
// its config file, what `clean --bin` deletes and its .gitignore block.
func (c *CmdRm) removePackage(root Path) {
	if c.Dir {
		rmPath(root)
		return
	}
	rmPath(root.Cd(packageFileName))
	for _, p := range packageGarbage(root, true) {
		rmPath(p)
	}
	EditGitignore(root, func(text string) string { return packageGitignore.set(text, false) })
}

// rmPath deletes the file or directory at p, and logs it.
func rmPath(p Path) {
	name := p.ToString() // before p is gone
	p.Remove()
	LogInfo("Deleted %s.", name)
}

// removeDefines removes the defines given by --define or --define-all, by
// name, from the package at root.
func (c *CmdRm) removeDefines(root Path) {
	pkg := LoadPackageAt(root)
	has := func(names []string, d string) bool { return slices.Contains(names, defineName(d)) }
	names := uniqueSorted(c.Define, strings.Compare) // so each is confirmed once, in order
	for _, name := range names {
		Assert(slices.ContainsFunc(pkg.Config.Defines, func(d string) bool { return defineName(d) == name }), "Define %s is not set in %s.", name, root.ToString())
		Confirm("Remove define %s from %s?", name, root.ToString())
	}
	if c.DefineAll {
		if len(pkg.Config.Defines) == 0 {
			LogWarn("Nothing to remove.")
			return
		}
		for _, d := range pkg.Config.Defines {
			names = append(names, defineName(d))
		}
		Confirm("Remove all defines %s from %s?", strings.Join(names, ", "), root.ToString())
	}
	pkg.Config.Defines = slices.DeleteFunc(slices.Clone(pkg.Config.Defines), func(d string) bool { return has(names, d) })
	root.Cd(packageFileName).WriteString(pkg.Config.Encode())
	for _, name := range names {
		LogInfo("Removed define %s.", name)
	}
	LogInfo("Success!")
}
