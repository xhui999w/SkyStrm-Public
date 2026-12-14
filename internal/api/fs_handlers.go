package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type localDirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type localBreadcrumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// detectDefaultMediaRoot returns the mounted media directory (e.g. Docker /media or SKYSTRM_MEDIA_ROOT)
// when present on disk so the folder picker opens directly inside the user's mapped media share.
func detectDefaultMediaRoot() string {
	if envRoot := strings.TrimSpace(os.Getenv("SKYSTRM_MEDIA_ROOT")); envRoot != "" {
		if info, err := os.Stat(envRoot); err == nil && info.IsDir() {
			if abs, err := filepath.Abs(filepath.Clean(envRoot)); err == nil {
				return abs
			}
			return filepath.Clean(envRoot)
		}
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat("/media"); err == nil && info.IsDir() {
			return "/media"
		}
	}
	return ""
}

func (s *Server) handleBrowseLocalFS(w http.ResponseWriter, r *http.Request) {
	reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
	rootParam := strings.TrimSpace(r.URL.Query().Get("root"))
	mediaRoot := detectDefaultMediaRoot()

	var rootAbs string
	if rootParam != "" {
		if abs, err := filepath.Abs(filepath.Clean(rootParam)); err == nil {
			rootAbs = abs
		} else {
			rootAbs = filepath.Clean(rootParam)
		}
	}

	// Windows drive root listing (only when unscoped)
	if runtime.GOOS == "windows" && rootAbs == "" && reqPath == "__drives__" {
		dirs := listWindowsDrives()
		writeJSON(w, http.StatusOK, map[string]any{
			"path":        "__drives__",
			"media_root":  mediaRoot,
			"parent_path": "",
			"at_root":     true,
			"exists":      true,
			"scoped":      false,
			"breadcrumbs": []localBreadcrumb{{Name: "磁盘列表", Path: "__drives__"}},
			"dirs":        dirs,
		})
		return
	}

	curPath := reqPath
	if curPath == "" || (rootAbs == "" && mediaRoot != "" && curPath == "./strm") {
		if rootAbs != "" {
			curPath = rootAbs
		} else if mediaRoot != "" {
			curPath = mediaRoot
		} else if cwd, err := os.Getwd(); err == nil {
			curPath = cwd
		} else if runtime.GOOS == "windows" {
			curPath = `C:\`
		} else {
			curPath = "/"
		}
	}

	curAbs, err := filepath.Abs(filepath.Clean(curPath))
	if err != nil {
		curAbs = filepath.Clean(curPath)
	}

	// Enforce root confinement when scoped (e.g. Emby watcher must stay inside full-sync local_dir)
	if rootAbs != "" && !isPathWithinRoot(curAbs, rootAbs) {
		curAbs = rootAbs
	}

	info, statErr := os.Stat(curAbs)
	exists := statErr == nil && info.IsDir()
	dirs := make([]localDirEntry, 0)
	if exists {
		entries, readErr := os.ReadDir(curAbs)
		if readErr == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				name := e.Name()
				if strings.HasPrefix(name, ".") {
					continue
				}
				dirs = append(dirs, localDirEntry{
					Name: name,
					Path: filepath.Join(curAbs, name),
				})
			}
			sort.Slice(dirs, func(i, j int) bool {
				return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
			})
		}
	}

	parentPath := ""
	atRoot := false
	if rootAbs != "" {
		if samePath(curAbs, rootAbs) {
			atRoot = true
		} else {
			p := filepath.Dir(curAbs)
			if isPathWithinRoot(p, rootAbs) {
				parentPath = p
			} else {
				parentPath = rootAbs
			}
		}
	} else {
		p := filepath.Dir(curAbs)
		if samePath(p, curAbs) {
			if runtime.GOOS == "windows" {
				parentPath = "__drives__"
			} else {
				atRoot = true
			}
		} else {
			parentPath = p
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":        curAbs,
		"root":        rootAbs,
		"media_root":  mediaRoot,
		"parent_path": parentPath,
		"at_root":     atRoot,
		"exists":      exists,
		"scoped":      rootAbs != "",
		"breadcrumbs": buildLocalBreadcrumbs(curAbs, rootAbs),
		"dirs":        dirs,
	})
}

func (s *Server) handleMkdirLocalFS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
		Root   string `json:"root"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	parent := strings.TrimSpace(req.Parent)
	name := strings.TrimSpace(req.Name)
	if parent == "" || parent == "__drives__" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先进入具体目录后再新建文件夹"})
		return
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:*?"<>|`) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "文件夹名称不能为空且不能包含非法字符"})
		return
	}
	parentAbs, err := filepath.Abs(filepath.Clean(parent))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的父目录路径"})
		return
	}
	if rootParam := strings.TrimSpace(req.Root); rootParam != "" {
		rootAbs, _ := filepath.Abs(filepath.Clean(rootParam))
		if !isPathWithinRoot(parentAbs, rootAbs) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "超出允许的目录范围"})
			return
		}
	}
	target := filepath.Join(parentAbs, name)
	if err := os.MkdirAll(target, 0o755); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "创建文件夹失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "path": target})
}

func isPathWithinRoot(target, root string) bool {
	if samePath(target, root) {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func buildLocalBreadcrumbs(curAbs, rootAbs string) []localBreadcrumb {
	if rootAbs != "" {
		rootLabel := filepath.Base(rootAbs)
		if rootLabel == "" || rootLabel == "." || rootLabel == string(os.PathSeparator) {
			rootLabel = rootAbs
		}
		crumbs := []localBreadcrumb{{Name: rootLabel, Path: rootAbs}}
		rel, err := filepath.Rel(rootAbs, curAbs)
		if err != nil || rel == "." || rel == "" {
			return crumbs
		}
		acc := rootAbs
		for _, seg := range strings.Split(rel, string(os.PathSeparator)) {
			if seg == "" || seg == "." {
				continue
			}
			acc = filepath.Join(acc, seg)
			crumbs = append(crumbs, localBreadcrumb{Name: seg, Path: acc})
		}
		return crumbs
	}

	crumbs := make([]localBreadcrumb, 0, 6)
	if runtime.GOOS == "windows" {
		crumbs = append(crumbs, localBreadcrumb{Name: "磁盘", Path: "__drives__"})
		vol := filepath.VolumeName(curAbs)
		rest := strings.TrimPrefix(curAbs, vol)
		rootDir := vol + `\`
		crumbs = append(crumbs, localBreadcrumb{Name: vol, Path: rootDir})
		acc := rootDir
		for _, seg := range strings.Split(strings.Trim(rest, `\/`), `\`) {
			if seg == "" {
				continue
			}
			acc = filepath.Join(acc, seg)
			crumbs = append(crumbs, localBreadcrumb{Name: seg, Path: acc})
		}
		return crumbs
	}

	crumbs = append(crumbs, localBreadcrumb{Name: "/", Path: "/"})
	acc := "/"
	for _, seg := range strings.Split(strings.Trim(curAbs, "/"), "/") {
		if seg == "" {
			continue
		}
		acc = filepath.Join(acc, seg)
		crumbs = append(crumbs, localBreadcrumb{Name: seg, Path: acc})
	}
	return crumbs
}

func listWindowsDrives() []localDirEntry {
	out := make([]localDirEntry, 0, 8)
	for c := 'A'; c <= 'Z'; c++ {
		d := string(c) + `:\`
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			out = append(out, localDirEntry{Name: string(c) + ":", Path: d})
		}
	}
	return out
}
