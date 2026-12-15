package pipeline

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// VerifyContractLock deterministically rejects any edit to Step 1 locked RED contract test files.
func VerifyContractLock(lock ContractLock, changedFiles []string) LockViolation {
	locked := normalizePathList(lock.LockedFiles)
	changed := normalizePathList(changedFiles)
	modified := intersectSorted(locked, changed)
	if len(modified) == 0 {
		return LockViolation{}
	}
	return LockViolation{
		ModifiedFiles: modified,
		ContractSHA:   strings.TrimSpace(lock.ContractSHA),
		Reason:        fmt.Sprintf("locked contract files modified (%d): %s", len(modified), strings.Join(modified, ", ")),
	}
}

// SelectAffected ports scripts/gate.sh direct-importer and EmbedFiles package selection
// into pure Go and builds targeted -run regexes for large packages such as subsystems.
func SelectAffected(pkgs []PackageInfo, changed []string, lock ContractLock) AffectedPlan {
	normChanged := normalizePathList(changed)
	if len(pkgs) == 0 || len(normChanged) == 0 {
		return AffectedPlan{}
	}

	byDir := make(map[string]string, len(pkgs))
	byImport := make(map[string]PackageInfo, len(pkgs))
	byAsset := map[string]map[string]bool{}
	imports := make(map[string]map[string]bool, len(pkgs))
	modulePath := ""

	for _, pkg := range pkgs {
		dir := normalizePkgDir(pkg.Dir)
		imp := strings.TrimSpace(pkg.ImportPath)
		if imp == "" {
			continue
		}
		if modulePath == "" && strings.TrimSpace(pkg.ModulePath) != "" {
			modulePath = strings.TrimSpace(pkg.ModulePath)
		}
		byDir[dir] = imp
		byImport[imp] = pkg

		uses := map[string]bool{}
		for _, list := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
			for _, dep := range list {
				if dep = strings.TrimSpace(dep); dep != "" {
					uses[dep] = true
				}
			}
		}
		imports[imp] = uses

		for _, list := range [][]string{pkg.EmbedFiles, pkg.TestEmbedFiles, pkg.XTestEmbedFiles} {
			for _, asset := range list {
				assetPath := joinPkgAsset(dir, asset)
				if assetPath == "" {
					continue
				}
				if byAsset[assetPath] == nil {
					byAsset[assetPath] = map[string]bool{}
				}
				byAsset[assetPath][imp] = true
			}
		}
	}
	if modulePath == "" {
		modulePath = byDir["."]
	}

	owners := map[string]bool{}
	includeRootHygiene := false
	for _, file := range normChanged {
		if strings.HasSuffix(file, ".go") || strings.HasSuffix(file, ".json") {
			includeRootHygiene = true
		}
		for owner := range byAsset[file] {
			owners[owner] = true
		}
		if strings.HasSuffix(file, ".go") {
			dir := normalizePkgDir(path.Dir(file))
			if owner, ok := byDir[dir]; ok {
				owners[owner] = true
			} else if modulePath != "" {
				if dir == "." {
					owners[modulePath] = true
				} else {
					owners[modulePath+"/"+dir] = true
				}
			}
			continue
		}
		if len(byAsset[file]) > 0 {
			continue
		}
		for _, dir := range parentDirs(file) {
			if owner, ok := byDir[dir]; ok {
				owners[owner] = true
				break
			}
		}
	}

	dependents := map[string]bool{}
	for name, uses := range imports {
		if owners[name] {
			continue
		}
		for owner := range owners {
			if uses[owner] {
				dependents[name] = true
				break
			}
		}
	}

	selectedSet := map[string]bool{}
	for name := range owners {
		if _, known := imports[name]; known {
			selectedSet[name] = true
		}
	}
	for name := range dependents {
		selectedSet[name] = true
	}

	rootImport := byDir["."]
	if includeRootHygiene && rootImport != "" {
		selectedSet[rootImport] = true
	}

	ownerList := sortedPackageNames(owners, rootImport, imports)
	dependentList := sortedPackageNames(dependents, rootImport, imports)
	selectedList := sortedPackageNames(selectedSet, rootImport, imports)

	targeted := buildTargetedRunMap(selectedSet, byImport, modulePath, lock)
	return AffectedPlan{
		OwnerPackages:      ownerList,
		DependentPackages:  dependentList,
		SelectedPackages:   selectedList,
		TargetedRun:        targeted,
		IncludeRootHygiene: includeRootHygiene,
	}
}

func buildTargetedRunMap(
	selected map[string]bool,
	byImport map[string]PackageInfo,
	modulePath string,
	lock ContractLock,
) map[string]string {
	out := map[string]string{}
	for imp := range selected {
		if !isLargePackage(imp, modulePath) {
			continue
		}
		pkg := byImport[imp]
		expr := buildTargetedRunExpr(pkg.TestFunctions, lock.TestPatterns)
		if expr != "" {
			out[imp] = expr
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isLargePackage(importPath, modulePath string) bool {
	if modulePath != "" && importPath == modulePath+"/subsystems" {
		return true
	}
	return strings.HasSuffix(importPath, "/subsystems")
}

func buildTargetedRunExpr(testFuncs, lockPatterns []string) string {
	combined := mergeUniqueStrings(lockPatterns, testFuncs)
	if len(combined) == 0 {
		return ""
	}
	slices.Sort(combined)
	parts := make([]string, 0, len(combined))
	for _, pat := range combined {
		if isPlainIdentifier(pat) {
			parts = append(parts, regexp.QuoteMeta(pat))
		} else {
			parts = append(parts, pat)
		}
	}
	return "^(" + strings.Join(parts, "|") + ")$"
}

func isPlainIdentifier(s string) bool {
	for _, r := range s {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return s != ""
}

func normalizePkgDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == "." || dir == "./" {
		return "."
	}
	clean := normalizePath(dir)
	if clean == "" {
		return "."
	}
	return clean
}

func joinPkgAsset(pkgDir, asset string) string {
	asset = normalizePath(asset)
	if asset == "" {
		return ""
	}
	if pkgDir == "." || pkgDir == "" {
		return asset
	}
	return normalizePath(pkgDir + "/" + asset)
}

func parentDirs(file string) []string {
	var out []string
	cur := normalizePkgDir(path.Dir(file))
	for {
		out = append(out, cur)
		if cur == "." {
			break
		}
		next := normalizePkgDir(path.Dir(cur))
		if next == cur {
			break
		}
		cur = next
	}
	return out
}

func sortedPackageNames(set map[string]bool, rootImport string, known map[string]map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for name := range set {
		if _, ok := known[name]; !ok {
			continue
		}
		if rootImport != "" && name == rootImport {
			out = append(out, ".")
		} else {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
