package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	rootDir   string
	port      string
	authToken string
)

type FileInfo struct {
	Name    string `json:"name"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

type ListResponse struct {
	Path  string    `json:"path"`
	Files []FileInfo `json:"files"`
	Error string    `json:"error,omitempty"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

func generateToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func saveToken(token string) {
	exePath, _ := os.Executable()
	dir := filepath.Dir(exePath)
	if dir == "." {
		dir, _ = os.Getwd()
	}
	tokenPath := filepath.Join(dir, "token.txt")
	os.WriteFile(tokenPath, []byte(token), 0600)
}

func authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("auth")
		if token == "" {
			cookie, err := r.Cookie("auth_token")
			if err == nil {
				token = cookie.Value
			}
		}

		if token != authToken {
			time.Sleep(2 * time.Second)
			http.Error(w, "Unauthorized access", http.StatusUnauthorized)
			return
		}

		if r.URL.Query().Get("auth") != "" {
			http.SetCookie(w, &http.Cookie{
				Name:     "auth_token",
				Value:    authToken,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
		}
		next(w, r)
	}
}

func validatePath(path string) bool {
	absRoot, _ := filepath.Abs(rootDir)
	absPath, err := filepath.Abs(filepath.Join(rootDir, path))
	if err != nil {
		return false
	}
	return strings.HasPrefix(absPath, absRoot)
}

func listHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	requestedPath := r.URL.Query().Get("path")
	if requestedPath == "" {
		requestedPath = "/"
	}

	if !validatePath(requestedPath) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListResponse{Error: "Access denied"})
		return
	}

	fullPath := filepath.Join(rootDir, filepath.FromSlash(requestedPath))
	entries, err := os.ReadDir(fullPath)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ListResponse{Error: err.Error()})
		return
	}

	files := make([]FileInfo, 0, len(entries))
	for _, entry := range entries {
		info, _ := entry.Info()
		files = append(files, FileInfo{
			Name:    entry.Name(),
			IsDir:   entry.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().Unix(),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ListResponse{
		Path:  requestedPath,
		Files: files,
	})
}

var mimeTypes = map[string]string{
	".txt":  "text/plain",
	".html": "text/html",
	".htm":  "text/html",
	".css":  "text/css",
	".js":   "application/javascript",
	".json": "application/json",
	".xml":  "application/xml",
	".pdf":  "application/pdf",
	".zip":  "application/zip",
	".gz":   "application/gzip",
	".tar":  "application/x-tar",
	".rar":  "application/x-rar-compressed",
	".7z":   "application/x-7z-compressed",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".bmp":  "image/bmp",
	".m3u":  "audio/x-mpegurl",
	".m3u8": "audio/x-mpegurl",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".avi":  "video/x-msvideo",
	".mov":  "video/quicktime",
	".md":   "text/markdown",
	".go":   "text/plain; charset=utf-8",
	".rs":   "text/plain; charset=utf-8",
	".py":   "text/plain; charset=utf-8",
	".sh":   "text/plain; charset=utf-8",
	".bat":  "text/plain; charset=utf-8",
	".log":  "text/plain; charset=utf-8",
}

func downloadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	filePath := r.URL.Query().Get("file")
	if filePath == "" {
		http.Error(w, "Missing file parameter", http.StatusBadRequest)
		return
	}

	if !validatePath(filePath) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(rootDir, filepath.FromSlash(filePath))
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	mimeType := "application/octet-stream"
	if mt, ok := mimeTypes[ext]; ok {
		mimeType = mt
	}

	textExts := []string{".txt", ".sh", ".go", ".py", ".js", ".css", ".log"}
	for _, te := range textExts {
		if ext == te {
			mimeType = "text/plain; charset=utf-8"
			break
		}
	}

	if r.URL.Query().Get("inline") == "1" {
		w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.PathEscape(filepath.Base(filePath)))
	} else {
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(filePath)))
	}

	// Wrap text files in HTML for white text in preview
	if r.URL.Query().Get("preview") == "1" {
		ext := strings.ToLower(filepath.Ext(filePath))
		textExts := map[string]bool{".txt": true, ".sh": true, ".go": true, ".py": true, ".js": true, ".css": true, ".html": true, ".htm": true, ".json": true, ".xml": true, ".md": true, ".log": true, ".m3u": true}
		if textExts[ext] {
			data, err := os.ReadFile(fullPath)
			if err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				escaped := strings.ReplaceAll(string(data), "<", "&lt;")
				escaped = strings.ReplaceAll(escaped, ">", "&gt;")
				w.Write([]byte("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><style>body{background:#1a1a1a;color:#fff;font-family:monospace;white-space:pre-wrap;word-wrap:break-word;padding:20px;margin:0;}</style></head><body>" + escaped + "</body></html>"))
				return
			}
		}
	}

	w.Header().Set("Content-Type", mimeType)
	http.ServeFile(w, r, fullPath)
}

func uploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	path := r.URL.Query().Get("path")
	if path == "" {
		path = "/"
	}

	if !validatePath(path) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ErrorResponse{Error: "Access denied"})
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ErrorResponse{Error: err.Error()})
		return
	}
	defer file.Close()

	fullDir := filepath.Join(rootDir, filepath.FromSlash(path))
	if err := os.MkdirAll(fullDir, 0755); err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ErrorResponse{Error: err.Error()})
		return
	}

	fullPath := filepath.Join(fullDir, header.Filename)
	out, err := os.Create(fullPath)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ErrorResponse{Error: err.Error()})
		return
	}
	defer out.Close()

	_, err = io.Copy(out, file)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ErrorResponse{Error: err.Error()})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok", "file": header.Filename})
}

const indexHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Tunnl - Remote File Manager</title>
<style>
* { box-sizing: border-box; margin: 0; padding: 0; }
body { font-family: 'Courier New', Courier, monospace; background: #1a1a1a; color: #e0e0e0; min-height: 100vh; font-size: 14px; }
.container { max-width: 1200px; margin: 0 auto; padding: 20px; }
header { display: flex; justify-content: space-between; align-items: center; padding: 20px 0; border-bottom: 1px solid #333; }
h1 { font-size: 1.5rem; font-weight: 300; letter-spacing: 2px; }
.breadcrumb { padding: 15px 0; font-size: 0.9rem; color: #888; }
.breadcrumb a { color: #4a9eff; text-decoration: none; }
.breadcrumb a:hover { text-decoration: underline; }
.toolbar { display: flex; gap: 10px; margin-bottom: 20px; }
.btn { padding: 10px 20px; border: 1px solid #444; border-radius: 4px; cursor: pointer; font-size: 0.9rem; transition: 0.1s; background: #333; color: #fff; }
.btn:hover { background: #444; box-shadow: 0 2px 4px rgba(0,0,0,0.5); }
.btn-primary { background: #4a9eff; color: #fff; }
.btn-secondary { background: #333; color: #e0e0e0; }
.file-list { background: #252525; border-radius: 8px; overflow: hidden; }
.file-item { display: flex; align-items: center; padding: 12px 20px; border-bottom: 1px solid #333; transition: background 0.2s; }
.file-item:last-child { border-bottom: none; }
.file-item:hover { background: #2a2a2a; }
.file-icon { width: 40px; font-size: 1.2rem; }
.file-name { flex: 1; }
.file-name a { color: #e0e0e0; text-decoration: none; }
.file-name a:hover { color: #4a9eff; }
.file-size { width: 100px; text-align: right; color: #888; font-size: 0.85rem; }
.file-date { width: 150px; text-align: right; color: #888; font-size: 0.85rem; }
.upload-zone { display: none; position: fixed; top: 0; left: 0; width: 100%; height: 100%; background: rgba(0,0,0,0.8); z-index: 100; justify-content: center; align-items: center; }
.upload-zone.active { display: flex; }
.upload-box { background: #252525; padding: 40px; border-radius: 8px; text-align: center; width: 400px; }
.upload-box h2 { margin-bottom: 20px; }
.drop-area { border: 2px dashed #444; padding: 40px; margin: 20px 0; border-radius: 4px; }
.drop-area.dragover { border-color: #4a9eff; background: rgba(74,158,255,0.1); }
#fileInput { display: none; }
.error { background: #4a2a2a; color: #ff6b6b; padding: 10px 20px; border-radius: 4px; margin-bottom: 20px; }
.empty { text-align: center; padding: 40px; color: #666; }
.preview-zone { display: none; position: fixed; top: 0; left: 0; width: 100%; height: 100%; background: #1a1a1a; z-index: 200; }
.preview-zone.active { display: block; }
.preview-toolbar { display: flex; justify-content: space-between; align-items: center; padding: 15px 20px; background: #252525; border-bottom: 1px solid #333; }
.preview-filename { font-size: 1rem; color: #e0e0e0; }
.preview-actions { display: flex; gap: 10px; }
.preview-content { padding: 20px; height: calc(100% - 60px); overflow: auto; color: #fff; }
.preview-content iframe, .preview-content img { width: 100%; height: 100%; border: none; background: #1a1a1a; }
/* Audio Player Styles */
.audio-player { background: #252525; border-radius: 4px; padding: 20px; margin-bottom: 15px; }
.audio-player audio { width: 100%; height: 40px; background: #1a1a1a; border: none; border-radius: 4px; }
.track-list { background: #252525; border-radius: 4px; max-height: 300px; overflow-y: auto; }
.track-item { padding: 10px 15px; border-bottom: 1px solid #333; cursor: pointer; transition: background 0.2s; display: flex; align-items: center; gap: 10px; }
.track-item:last-child { border-bottom: none; }
.track-item:hover { background: #2a2a2a; }
.track-item.active { background: #2a3a4a; border-left: 3px solid #4a9eff; }
.track-item.playing { background: #2a3a4a; border-left: 3px solid #4a9eff; }
.track-number { color: #666; font-size: 0.8rem; width: 25px; }
.track-name { flex: 1; color: #e0e0e0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.track-duration { color: #666; font-size: 0.8rem; }
</style>
</style>
</head>
<body>
<div class="container">
<header>
<h1>⬡ Tunnl</h1>
</header>
<div class="breadcrumb" id="breadcrumb"></div>
<div class="toolbar">
<button class="btn btn-primary" onclick="showUpload()">↑ Upload</button>
<button class="btn btn-secondary" onclick="goUp()">↑↑ Up</button>
</div>
<div class="file-list" id="fileList"></div>
</div>
<div class="upload-zone" id="uploadZone">
<div class="upload-box">
<h2>Upload File</h2>
<div class="drop-area" id="dropArea" onclick="document.getElementById('fileInput').click()">
<p>Click or drag file here</p>
</div>
<input type="file" id="fileInput" onchange="handleFileSelect(event)">
<div id="fileIndicator" style="color:#e0e0e0;font-family:monospace;margin:10px 0;min-height:20px;"></div>
<button class="btn btn-secondary" onclick="hideUpload()">Cancel</button>
<button class="btn btn-primary" onclick="uploadFile()" style="margin-left:10px">Upload</button>
</div>
</div>
<div class="preview-zone" id="previewZone">
<div class="preview-toolbar">
<div class="preview-filename" id="previewFilename"></div>
<div class="preview-actions">
<button class="btn btn-primary" onclick="downloadCurrentFile()">[Download]</button>
<button class="btn btn-secondary" onclick="closePreview()">[Back]</button>
</div>
</div>
<div class="preview-content" id="previewContent"></div>
</div>
<script>
let currentPath = '/';

function getAuth() {
    const params = new URLSearchParams(window.location.search);
    return params.get('auth') || '';
}


async function loadFiles() {
    try {
        const res = await fetch('/api/list?path=' + encodeURIComponent(currentPath) + '&auth=' + getAuth());
        const data = await res.json();
        if (data.error) {
            document.getElementById('fileList').innerHTML = '<div class="error">' + data.error + '</div>';
            return;
        }
        renderFiles(data);
    } catch (e) {
        document.getElementById('fileList').innerHTML = '<div class="error">Connection error</div>';
    }
}

function renderFiles(data) {
    const list = document.getElementById('fileList');
    const breadcrumb = document.getElementById('breadcrumb');
    
    let crumbs = '<a href="#" onclick="navigateTo(\'/\')">Home</a>';
    let parts = currentPath.split('/').filter(p => p);
    let path = '';
    parts.forEach(p => {
        path += '/' + p;
        crumbs += ' / <a href="#" onclick="navigateTo(\'' + path + '\')">' + p + '</a>';
    });
    breadcrumb.innerHTML = crumbs;
    
    if (data.files.length === 0) {
        list.innerHTML = '<div class="empty">Empty directory</div>';
        return;
    }
    
    const dirs = data.files.filter(f => f.isDir).sort((a,b) => a.name.localeCompare(b.name));
    const files = data.files.filter(f => !f.isDir).sort((a,b) => a.name.localeCompare(b.name));
    
    let html = '';
    dirs.concat(files).forEach(f => {
        const icon = f.isDir ? '📁' : '📄';
        const size = f.isDir ? '-' : formatSize(f.size);
        const date = new Date(f.modTime * 1000).toLocaleString();
        const clickAction = f.isDir ? 'navigateTo(\'' + currentPath + '/' + f.name + '\')' : 'openPreview(\'' + f.name + '\')';
        html += '<div class="file-item"><div class="file-icon">' + icon + '</div><div class="file-name"><a href="#" onclick="' + clickAction + '">' + f.name + '</a></div><div class="file-size">' + size + '</div><div class="file-date">' + date + '</div></div>';
    });
    list.innerHTML = html;
}

function formatSize(bytes) {
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024*1024) return (bytes/1024).toFixed(1) + ' KB';
    if (bytes < 1024*1024*1024) return (bytes/(1024*1024)).toFixed(1) + ' MB';
    return (bytes/(1024*1024*1024)).toFixed(1) + ' GB';
}

function navigateTo(path) {
    currentPath = path.replace(/\/+/g, '/');
    if (!currentPath.startsWith('/')) currentPath = '/' + currentPath;
    loadFiles();
}

function goUp() {
    const parts = currentPath.split('/').filter(p => p);
    parts.pop();
    navigateTo(parts.join('/'));
}

function openPreview(filename) {
    const filePath = currentPath + '/' + filename;
    const auth = getAuth();
    const url = '/api/download?file=' + encodeURIComponent(filePath) + '&auth=' + auth + '&inline=1';
    currentFile = filePath;
    document.getElementById('previewFilename').textContent = filename;
    const ext = filename.split('.').pop().toLowerCase();
    const isImage = ['png','jpg','jpeg','gif','webp','svg','bmp'].includes(ext);
    const isAudio = ['mp3','wav','ogg','m4a','flac','aac'].includes(ext);
    const isVideo = ['mp4','webm','avi','mov','mkv'].includes(ext);
    const isText = ['txt','sh','go','py','js','css','html','htm','json','xml','md','log'].includes(ext);
    const isM3U = ext === 'm3u' || ext === 'm3u8';
    const content = document.getElementById('previewContent');
    if (isImage) {
        content.innerHTML = '<img src="' + url + '" alt="' + filename + '">';
    } else if (isM3U) {
        loadPlaylist(filePath, auth);
    } else if (isAudio) {
        content.innerHTML = '<div class="audio-player"><audio id="audioPlayer" controls autoplay><source src="' + url + '"></audio></div>';
    } else if (isVideo) {
        content.innerHTML = '<video controls autoplay style="max-width:100%;max-height:100%;"><source src="' + url + '"></video>';
    } else if (isText) {
        const textUrl = '/api/download?file=' + encodeURIComponent(filePath) + '&auth=' + auth + '&inline=1&preview=1';
        content.innerHTML = '<iframe src="' + textUrl + '"></iframe>';
    } else {
        content.innerHTML = '<div style="padding:40px;text-align:center;color:#666;">Preview not available<br><br><a href="' + url + '" class="btn btn-primary" download>[Download File]</a></div>';
    }
    document.getElementById('previewZone').classList.add('active');
}

let playlist = [];
let currentTrackIndex = 0;
let currentAudioPlayer = null;

async function loadPlaylist(filePath, auth) {
    try {
        const url = '/api/download?file=' + encodeURIComponent(filePath) + '&auth=' + auth;
        const res = await fetch(url);
        const text = await res.text();
        const lines = text.split('\n');
        playlist = [];
        lines.forEach(line => {
            line = line.trim();
            if (line && !line.startsWith('#')) {
                let trackUrl = line;
                if (!line.startsWith('http://') && !line.startsWith('https://')) {
                    const baseDir = filePath.substring(0, filePath.lastIndexOf('/'));
                    trackUrl = baseDir + '/' + line;
                }
                const trackName = line.split('/').pop();
                playlist.push({ url: trackUrl, name: trackName });
            }
        });
        renderPlaylistPlayer(auth);
    } catch (e) {
        document.getElementById('previewContent').innerHTML = '<div style="padding:40px;text-align:center;color:#666;">Failed to load playlist</div>';
    }
}

function renderPlaylistPlayer(auth) {
    const content = document.getElementById('previewContent');
    let html = '<div class="audio-player"><audio id="audioPlayer" controls autoplay></audio></div>';
    html += '<div class="track-list" id="trackList">';
    playlist.forEach((track, i) => {
        const trackUrl = track.url.startsWith('http') ? track.url : '/api/download?file=' + encodeURIComponent(track.url) + '&auth=' + auth;
        html += '<div class="track-item" data-index="' + i + '" onclick="playTrack(' + i + ')"><span class="track-number">' + (i+1) + '</span><span class="track-name">' + track.name + '</span></div>';
    });
    html += '</div>';
    content.innerHTML = html;
    
    currentAudioPlayer = document.getElementById('audioPlayer');
    currentAudioPlayer.addEventListener('ended', playNextTrack);
    if (playlist.length > 0) {
        playTrack(0);
    }
}

function playTrack(index) {
    if (!currentAudioPlayer || index < 0 || index >= playlist.length) return;
    currentTrackIndex = index;
    const auth = getAuth();
    const track = playlist[index];
    let trackUrl = track.url;
    if (!track.url.startsWith('http')) {
        trackUrl = '/api/download?file=' + encodeURIComponent(track.url) + '&auth=' + auth;
    }
    currentAudioPlayer.src = trackUrl;
    currentAudioPlayer.play();
    
    document.querySelectorAll('.track-item').forEach((item, i) => {
        item.classList.toggle('playing', i === index);
    });
}

function playNextTrack() {
    if (currentTrackIndex < playlist.length - 1) {
        playTrack(currentTrackIndex + 1);
    }
}

let currentFile = '';

function closePreview() {
    document.getElementById('previewZone').classList.remove('active');
    currentFile = '';
    playlist = [];
    currentTrackIndex = 0;
    currentAudioPlayer = null;
}

function downloadCurrentFile() {
    if (currentFile) {
        const filename = currentFile.split('/').pop();
        window.location.href = '/api/download?file=' + encodeURIComponent(currentFile) + '&auth=' + getAuth();
    }
}

function download(filename) {
    window.location.href = '/api/download?file=' + encodeURIComponent(currentPath + '/' + filename) + '&auth=' + getAuth();
}

function showUpload() {
    document.getElementById('uploadZone').classList.add('active');
}

function hideUpload() {
    document.getElementById('uploadZone').classList.remove('active');
    document.getElementById('fileInput').value = '';
}

function handleFileSelect(e) {
    selectedFile = e.target.files[0];
    document.getElementById('fileIndicator').textContent = selectedFile ? selectedFile.name : '';
}

const dropArea = document.getElementById('dropArea');
dropArea.addEventListener('dragover', e => { e.preventDefault(); dropArea.classList.add('dragover'); });
dropArea.addEventListener('dragleave', () => dropArea.classList.remove('dragover'));
dropArea.addEventListener('drop', e => {
    e.preventDefault();
    dropArea.classList.remove('dragover');
    selectedFile = e.dataTransfer.files[0];
});

async function uploadFile() {
    if (!selectedFile) return;
    const formData = new FormData();
    formData.append('file', selectedFile);
    try {
        const res = await fetch('/api/upload?path=' + encodeURIComponent(currentPath) + '&auth=' + getAuth(), {
            method: 'POST',
            body: formData
        });
        const data = await res.json();
        if (data.error) {
            alert('Error: ' + data.error);
        } else {
            hideUpload();
            loadFiles();
        }
    } catch (e) {
        alert('Upload failed');
    }
}

loadFiles();
</script>
</body>
</html>`

func main() {
	flag.StringVar(&rootDir, "root", "", "Root directory (default: user home)")
	flag.StringVar(&port, "port", "8080", "Port to listen on")
	flag.Parse()

	if rootDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Println("Error: cannot determine home directory")
			os.Exit(1)
		}
		rootDir = home
	}

	rootDir = filepath.Clean(rootDir)
	authToken = generateToken()
	saveToken(authToken)

	http.HandleFunc("/api/list", authMiddleware(listHandler))
	http.HandleFunc("/api/download", authMiddleware(downloadHandler))
	http.HandleFunc("/api/upload", authMiddleware(uploadHandler))

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(indexHTML))
			return
		}
		http.NotFound(w, r)
	})

	listener, err := net.Listen("tcp", "0.0.0.0:"+port)
	if err != nil {
		fmt.Printf("Error: %v\n", err)
		os.Exit(1)
	}

	actualPort := listener.Addr().(*net.TCPAddr).Port

	fmt.Printf("\n--- Tunnl READY ---\n")
	fmt.Printf("ROOT: %s\n", rootDir)
	fmt.Printf("URL: http://0.0.0.0:%d/?auth=%s\n", actualPort, authToken)
	fmt.Printf("TOKEN: %s\n", authToken)
	fmt.Printf("------------------\n")

	server := &http.Server{
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 0,
	}
	server.Serve(listener)
}