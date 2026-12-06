package main

// CmdClean deletes the build caches of packages, so their next build starts
// from scratch, and with --bin also all libraries and .gdextension files in
// their roots. With --id it deletes only the cache of one build ID, and with
// --id-custom the caches of all build IDs, keeping the build without an ID.
// With --list it lists the build IDs instead. Their hidden directories get a
// .gdignore file, if missing.
type CmdClean struct {
	Paths    []string `arg:"positional" placeholder:"PATH" help:"clean the packages containing these paths; PATH/... cleans all packages inside PATH, e.g. res://... the whole project [default: ..., all packages in the current directory]"`
	Bin      bool     `arg:"--bin" help:"also delete all libraries and .gdextension files in the package roots"`
	Id       string   `arg:"--id" placeholder:"ID" help:"delete only the build cache of this build ID, .gd++build/ID"`
	IdCustom bool     `arg:"--id-custom" help:"delete the build caches of all build IDs, but keep the build without an ID"`
	List     bool     `arg:"--list" help:"list the build IDs of the packages, one per line, and delete nothing"`
}

func (c *CmdClean) Run() {
	assertBuildId(c.Id)
	Assert(c.Id == "" || !c.IdCustom, "Invalid arguments: --id and --id-custom cannot be used together.")
	Assert(!c.List || c.Id == "" && !c.IdCustom && !c.Bin, "Invalid arguments: --list cannot be used with --id, --id-custom or --bin.")
	if c.List {
		c.list()
		return
	}
	// Check every path before deleting anything.
	var pkgs []Package
	dirty := false
	for _, root := range ParsePackagePaths(c.Paths) {
		pkgs = append(pkgs, LoadPackage(root))
		dirty = dirty || len(c.garbage(root)) > 0
	}
	if !dirty {
		LogInfo("Nothing to clean.")
	}
	for _, pkg := range pkgs {
		removeGarbage(pkg.Root, c.garbage(pkg.Root))
		pkg.HideInGodot()
	}
}

// garbage returns what cleaning the package at root deletes.
func (c *CmdClean) garbage(root Path) []Path {
	if c.Id == "" && !c.IdCustom {
		return packageGarbage(root, c.Bin)
	}
	var paths []Path
	for _, id := range buildIds(root) {
		if c.Id == "" || id == c.Id {
			paths = append(paths, buildCache(root, id))
		}
	}
	if c.Bin {
		paths = append(paths, packageBins(root)...)
	}
	return paths
}

// list prints a line per build ID of the packages: the package and the ID.
func (c *CmdClean) list() {
	var rows [][]string
	for _, root := range ParsePackagePaths(c.Paths) {
		for _, id := range buildIds(root) {
			rows = append(rows, []string{root.ToString(), id})
		}
	}
	if len(rows) == 0 {
		LogInfo("No build IDs.")
		return
	}
	PageResult(AlignColumns(rows, ""))
}
