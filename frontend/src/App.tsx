import React, { useState, useEffect, useRef } from 'react';
import { 
  Video, 
  Search, 
  Plus, 
  Cpu, 
  Play, 
  Loader2, 
  AlertTriangle, 
  CheckCircle2, 
  RefreshCw, 
  ArrowLeft, 
  Smile, 
  Sparkles,
  Flame,
  FileVideo,
  Clock,
  Database,
  Terminal,
  FolderOpen
} from 'lucide-react';

declare global {
  interface Window {
    electron: {
      selectVideoFile: () => Promise<string | null>;
      getBackendPort: () => Promise<string>;
      openLogFolder: () => Promise<boolean>;
      getLogFilePath: () => Promise<string>;
      onSidecarLog: (callback: (data: string) => void) => void;
    };
  }
}

interface MediaFile {
  media_id: string;
  file_path: string;
  file_name: string;
  file_size: number;
  duration: number;
  latest_workflow_id: string;
}

interface SearchResult {
  transcript_id: string;
  text: string;
  start_time: number;
  end_time: number;
  distance: number;
}

interface WorkflowStatus {
  workflow_id: string;
  media_id: string;
  file_name?: string;
  status: string; // PENDING, EXTRACTING_AUDIO, TRANSCRIBING, EMBEDDING, COMPLETED, FAILED
  description: string;
  progress: number;
}

export default function App() {
  const [port, setPort] = useState<string>('8080');
  const [ollamaStatus, setOllamaStatus] = useState<{ running: boolean; model_exists: boolean }>({ running: false, model_exists: false });
  const [checkingOllama, setCheckingOllama] = useState<boolean>(true);
  const [pullingModel, setPullingModel] = useState<boolean>(false);
  const [pullProgress, setPullProgress] = useState<number>(0);
  
  const [mediaList, setMediaList] = useState<MediaFile[]>([]);
  const [loadingMedia, setLoadingMedia] = useState<boolean>(true);
  
  const [activeTab, setActiveTab] = useState<'videos' | 'workflows'>('videos');
  const [activeWorkflows, setActiveWorkflows] = useState<Record<string, WorkflowStatus>>({});
  
  // Selection
  const [selectedMedia, setSelectedMedia] = useState<MediaFile | null>(null);
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [searchResults, setSearchResults] = useState<SearchResult[]>([]);
  const [searching, setSearching] = useState<boolean>(false);
  
  const videoPlayerRef = useRef<HTMLVideoElement | null>(null);
  
  // Sidecar logs state
  const [sidecarLogs, setSidecarLogs] = useState<string[]>([]);
  const [showLogsDrawer, setShowLogsDrawer] = useState<boolean>(false);
  const [logFilePath, setLogFilePath] = useState<string>('');
  const logsEndRef = useRef<HTMLDivElement | null>(null);

  // 1. Fetch Backend Port and Setup
  useEffect(() => {
    if (window.electron) {
      window.electron.getBackendPort().then((p) => {
        setPort(p);
      });
      window.electron.getLogFilePath().then((path) => {
        setLogFilePath(path);
      });
      window.electron.onSidecarLog((data) => {
        setSidecarLogs((prev) => {
          const next = [...prev, data];
          if (next.length > 300) {
            return next.slice(next.length - 300); // keep last 300 lines
          }
          return next;
        });
      });
    }
  }, []);

  // Auto-scroll logs drawer to the bottom
  useEffect(() => {
    if (logsEndRef.current) {
      logsEndRef.current.scrollIntoView({ behavior: 'smooth' });
    }
  }, [sidecarLogs, showLogsDrawer]);

  const API_BASE = `http://localhost:${port}`;

  // 2. Check Ollama Status
  const checkOllama = async () => {
    setCheckingOllama(true);
    try {
      const res = await fetch(`${API_BASE}/api/ollama/status`);
      if (res.ok) {
        const data = await res.json();
        setOllamaStatus(data);
      } else {
        setOllamaStatus({ running: false, model_exists: false });
      }
    } catch (e) {
      setOllamaStatus({ running: false, model_exists: false });
    } finally {
      setCheckingOllama(false);
    }
  };

  useEffect(() => {
    checkOllama();
    // Refresh status periodically
    const timer = setInterval(checkOllama, 10000);
    return () => clearInterval(timer);
  }, [port]);

  // 3. Setup Server-Sent Events (SSE) for Real-Time Workflows
  useEffect(() => {
    if (!port) return;

    console.log("Connecting to Workflow SSE stream...");
    const evs = new EventSource(`${API_BASE}/api/workflow/stream`);

    evs.addEventListener('workflow_progress', (e) => {
      try {
        const wf: WorkflowStatus = JSON.parse(e.data);
        setActiveWorkflows((prev) => ({
          ...prev,
          [wf.workflow_id]: wf,
        }));

        // Refresh media list if a workflow finishes
        if (wf.status === 'COMPLETED' || wf.status === 'FAILED') {
          fetchMediaList();
        }
      } catch (err) {
        console.error("Failed to parse workflow progress event", err);
      }
    });

    evs.addEventListener('ollama_pull_start', () => {
      setPullingModel(true);
      setPullProgress(0);
    });

    evs.addEventListener('ollama_pull_progress', (e) => {
      try {
        const progressData = JSON.parse(e.data);
        setPullProgress(progressData.progress);
      } catch (err) {
        console.error("Failed to parse pulling progress", err);
      }
    });

    evs.addEventListener('ollama_pull_complete', () => {
      setPullingModel(false);
      checkOllama();
    });

    evs.addEventListener('ollama_pull_error', (e) => {
      setPullingModel(false);
      alert(`Failed to pull model: ${e.data}`);
    });

    return () => {
      evs.close();
    };
  }, [port]);

  // 4. Fetch Media List
  const fetchMediaList = async () => {
    setLoadingMedia(true);
    try {
      const res = await fetch(`${API_BASE}/api/media/list`);
      if (res.ok) {
        const data = await res.json();
        setMediaList(data || []);
      }
    } catch (e) {
      console.error("Error fetching media list", e);
    } finally {
      setLoadingMedia(false);
    }
  };

  useEffect(() => {
    if (port) {
      fetchMediaList();
    }
  }, [port]);

  // 5. Select File and Trigger Import
  const handleImportVideo = async () => {
    if (!window.electron) {
      alert("This is only available in Desktop mode");
      return;
    }

    try {
      const filePath = await window.electron.selectVideoFile();
      if (!filePath) return; // User cancelled

      // Call import API
      const res = await fetch(`${API_BASE}/api/media/import`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ file_path: filePath }),
      });

      if (!res.ok) {
        const errTxt = await res.text();
        alert(`Failed to start import: ${errTxt}`);
        return;
      }

      const info = await res.json();
      
      // Instantly switch to workflows tab to show progress
      setActiveTab('workflows');
      fetchMediaList();

      // Create an initial local workflow entry
      const fileName = filePath.split(/[\\/]/).pop() || filePath;
      setActiveWorkflows((prev) => ({
        ...prev,
        [info.workflow_id]: {
          workflow_id: info.workflow_id,
          media_id: info.media_id,
          file_name: fileName,
          status: 'PENDING',
          description: 'Queued processing...',
          progress: 0.0,
        },
      }));
    } catch (e) {
      console.error("Failed to import", e);
      alert("Error starting import process");
    }
  };

  // 6. Handle Search
  const handleSearch = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!searchQuery.trim() || !selectedMedia) return;

    setSearching(true);
    try {
      const res = await fetch(
        `${API_BASE}/api/search?q=${encodeURIComponent(searchQuery)}&media_id=${selectedMedia.media_id}`
      );
      if (res.ok) {
        const results = await res.json();
        setSearchResults(results);
      } else {
        alert("Search failed. Ensure Ollama is running.");
      }
    } catch (err) {
      console.error(err);
      alert("Search error.");
    } finally {
      setSearching(false);
    }
  };

  // 7. Seek to Timestamp in Video Player
  const seekToSeconds = (seconds: number) => {
    if (videoPlayerRef.current) {
      videoPlayerRef.current.currentTime = seconds;
      videoPlayerRef.current.play();
    }
  };

  // 8. Pull Ollama Model
  const handlePullModel = async () => {
    setPullingModel(true);
    try {
      await fetch(`${API_BASE}/api/ollama/pull`, { method: 'POST' });
    } catch (err) {
      setPullingModel(false);
      alert("Failed to trigger model download.");
    }
  };

  // Human Readable File Size
  const formatSize = (bytes: number) => {
    if (bytes === 0) return '0 Bytes';
    const k = 1024;
    const sizes = ['Bytes', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i];
  };

  // Human Readable Duration
  const formatDuration = (secs: number) => {
    const m = Math.floor(secs / 60);
    const s = Math.floor(secs % 60);
    return `${m}:${s < 10 ? '0' : ''}${s}`;
  };

  return (
    <div className="flex flex-col h-full w-full bg-slate-950 text-slate-100 font-sans">
      
      {/* 1. TOP HEADER NAVIGATION */}
      <header className="flex items-center justify-between px-6 py-4 bg-slate-900 border-b border-slate-800">
        <div className="flex items-center gap-3">
          <div className="flex items-center justify-center w-10 h-10 rounded-xl bg-brand-600 text-white shadow-lg shadow-brand-500/20">
            <Smile className="w-6 h-6 animate-pulse" />
          </div>
          <div>
            <h1 className="text-xl font-bold tracking-tight text-white flex items-center gap-2">
              มีรอยยิ้ม <span className="text-xs px-2.5 py-0.5 rounded-full bg-brand-500/10 text-brand-400 border border-brand-500/20">Media Yim</span>
            </h1>
            <p className="text-xs text-slate-400">AI-Powered Offline Semantic Video Search</p>
          </div>
        </div>

        {/* Ollama Status Badge */}
        <div className="flex items-center gap-3">
          {checkingOllama ? (
            <div className="flex items-center gap-2 text-xs text-slate-400">
              <Loader2 className="w-4 h-4 animate-spin text-slate-500" />
              Checking AI Service...
            </div>
          ) : !ollamaStatus.running ? (
            <div className="flex items-center gap-3 px-3 py-1.5 rounded-lg bg-rose-500/10 border border-rose-500/20 text-rose-400 text-xs">
              <AlertTriangle className="w-4 h-4 text-rose-500" />
              Ollama Not Installed/Running
              <button 
                onClick={checkOllama}
                className="hover:text-white underline font-semibold cursor-pointer"
              >
                Retry
              </button>
            </div>
          ) : !ollamaStatus.model_exists ? (
            <div className="flex items-center gap-3 px-3 py-1.5 rounded-lg bg-amber-500/10 border border-amber-500/20 text-amber-400 text-xs">
              <AlertTriangle className="w-4 h-4 text-amber-500" />
              Missing embedding model ('nomic-embed-text')
              {pullingModel ? (
                <div className="flex items-center gap-1.5 font-semibold">
                  <Loader2 className="w-3.5 h-3.5 animate-spin text-amber-500" />
                  Downloading ({pullProgress.toFixed(0)}%)
                </div>
              ) : (
                <button 
                  onClick={handlePullModel}
                  className="px-2 py-0.5 bg-amber-500 hover:bg-amber-600 text-slate-950 font-bold rounded cursor-pointer transition-colors"
                >
                  Download Model
                </button>
              )}
            </div>
          ) : (
            <div className="flex items-center gap-2 px-3 py-1.5 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-400 text-xs">
              <CheckCircle2 className="w-4 h-4 text-emerald-400" />
              AI Search Active (Ollama)
            </div>
          )}

          <button 
            onClick={checkOllama}
            className="p-1.5 bg-slate-800 hover:bg-slate-700 text-slate-300 rounded-lg transition-colors cursor-pointer"
            title="Refresh Ollama Check"
          >
            <RefreshCw className="w-4 h-4" />
          </button>

          <button 
            onClick={() => setShowLogsDrawer(!showLogsDrawer)}
            className={`p-1.5 rounded-lg transition-colors cursor-pointer flex items-center gap-1.5 text-xs font-semibold ${showLogsDrawer ? 'bg-brand-600 text-white' : 'bg-slate-800 hover:bg-slate-700 text-slate-300'}`}
            title="Toggle Live Go Sidecar Logs"
          >
            <Terminal className="w-4 h-4" />
            <span>Logs</span>
          </button>

          <button 
            onClick={() => window.electron ? window.electron.openLogFolder() : alert("Only available in Desktop mode")}
            className="p-1.5 bg-slate-800 hover:bg-slate-700 text-slate-300 rounded-lg transition-colors cursor-pointer flex items-center gap-1.5 text-xs font-semibold"
            title="Open Local Log Folder"
          >
            <FolderOpen className="w-4 h-4" />
            <span>Log Folder</span>
          </button>
        </div>
      </header>

      {/* 2. CORE WORKSPACE AREA */}
      {!selectedMedia ? (
        <main className="flex-1 overflow-hidden flex flex-col p-6">
          
          {/* Main Action Banner */}
          <div className="flex items-center justify-between mb-6">
            <div className="flex items-center gap-2">
              <button
                onClick={() => setActiveTab('videos')}
                className={`px-4 py-2 text-sm font-semibold rounded-lg transition-colors cursor-pointer ${activeTab === 'videos' ? 'bg-brand-600 text-white' : 'text-slate-400 hover:text-white hover:bg-slate-900'}`}
              >
                <span className="flex items-center gap-2">
                  <Video className="w-4 h-4" /> Videos ({mediaList.length})
                </span>
              </button>
              <button
                onClick={() => setActiveTab('workflows')}
                className={`px-4 py-2 text-sm font-semibold rounded-lg transition-colors cursor-pointer relative ${activeTab === 'workflows' ? 'bg-brand-600 text-white' : 'text-slate-400 hover:text-white hover:bg-slate-900'}`}
              >
                <span className="flex items-center gap-2">
                  <Cpu className="w-4 h-4" /> Operations
                  {Object.values(activeWorkflows).some(w => w.status !== 'COMPLETED' && w.status !== 'FAILED') && (
                    <span className="absolute -top-1 -right-1 w-2.5 h-2.5 bg-rose-500 rounded-full animate-ping" />
                  )}
                </span>
              </button>
            </div>

            <button
              onClick={handleImportVideo}
              className="flex items-center gap-2 px-4 py-2 text-sm font-bold bg-brand-500 hover:bg-brand-600 text-slate-950 rounded-xl transition-all shadow-lg shadow-brand-500/20 hover:-translate-y-0.5 cursor-pointer"
            >
              <Plus className="w-4 h-4 text-slate-950 stroke-[3px]" /> Import Video File
            </button>
          </div>

          {/* Sub-Views */}
          {activeTab === 'videos' ? (
            <div className="flex-1 overflow-y-auto">
              {loadingMedia ? (
                <div className="h-64 flex flex-col items-center justify-center gap-2 text-slate-400">
                  <Loader2 className="w-8 h-8 animate-spin text-brand-500" />
                  Loading video library...
                </div>
              ) : mediaList.length === 0 ? (
                <div className="flex-1 border border-dashed border-slate-800 rounded-2xl flex flex-col items-center justify-center p-12 text-center h-96">
                  <div className="w-16 h-16 rounded-2xl bg-slate-900 border border-slate-800 flex items-center justify-center text-slate-400 mb-4 shadow-xl">
                    <FileVideo className="w-8 h-8" />
                  </div>
                  <h3 className="text-lg font-bold text-white mb-1">Your video library is empty</h3>
                  <p className="text-slate-400 text-sm max-w-sm mb-6">Import local MP4 video files, then run transcription and vectorization to search through their speech content offline.</p>
                  <button
                    onClick={handleImportVideo}
                    className="flex items-center gap-2 px-5 py-2.5 text-sm font-bold bg-brand-500 hover:bg-brand-600 text-slate-950 rounded-xl transition-all shadow-lg cursor-pointer"
                  >
                    <Plus className="w-4 h-4 stroke-[3px]" /> Import First Video
                  </button>
                </div>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
                  {mediaList.map((media) => (
                    <div 
                      key={media.media_id}
                      onClick={() => {
                        setSelectedMedia(media);
                        setSearchQuery('');
                        setSearchResults([]);
                      }}
                      className="group flex flex-col bg-slate-900 border border-slate-800 hover:border-slate-700 hover:bg-slate-850 rounded-2xl p-5 cursor-pointer transition-all shadow-md hover:shadow-xl"
                    >
                      <div className="flex items-start gap-4">
                        <div className="w-12 h-12 rounded-xl bg-slate-950 border border-slate-800 flex items-center justify-center text-slate-400 group-hover:bg-brand-500/10 group-hover:text-brand-400 group-hover:border-brand-500/20 transition-all">
                          <Play className="w-5 h-5" />
                        </div>
                        <div className="flex-1 min-w-0">
                          <h4 className="font-bold text-white group-hover:text-brand-400 transition-colors truncate" title={media.file_name}>
                            {media.file_name}
                          </h4>
                          <p className="text-xs text-slate-400 truncate mt-0.5">{media.file_path}</p>
                        </div>
                      </div>

                      <div className="grid grid-cols-2 gap-4 mt-6 pt-4 border-t border-slate-800 text-xs text-slate-400">
                        <div className="flex items-center gap-1.5">
                          <Clock className="w-3.5 h-3.5 text-slate-500" />
                          <span>{formatDuration(media.duration)}</span>
                        </div>
                        <div className="flex items-center gap-1.5">
                          <Database className="w-3.5 h-3.5 text-slate-500" />
                          <span>{formatSize(media.file_size)}</span>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          ) : (
            <div className="flex-1 overflow-y-auto">
              <div className="max-w-3xl mx-auto space-y-4">
                {Object.keys(activeWorkflows).length === 0 ? (
                  <div className="text-center p-12 text-slate-500 border border-dashed border-slate-800 rounded-2xl">
                    No active operations found.
                  </div>
                ) : (
                  Object.values(activeWorkflows).reverse().map((wf) => (
                    <div key={wf.workflow_id} className="bg-slate-900 border border-slate-800 rounded-2xl p-5 shadow-lg">
                      <div className="flex justify-between items-start gap-4 mb-2">
                        <div>
                          <h4 className="font-bold text-white truncate max-w-lg">{wf.file_name || 'Processing File'}</h4>
                          <p className="text-xs text-slate-400 mt-0.5">{wf.description}</p>
                        </div>
                        <span className={`px-2.5 py-0.5 rounded-full text-xs font-bold ${
                          wf.status === 'COMPLETED' ? 'bg-emerald-500/10 text-emerald-400 border border-emerald-500/20' :
                          wf.status === 'FAILED' ? 'bg-rose-500/10 text-rose-400 border border-rose-500/20' :
                          'bg-brand-500/10 text-brand-400 border border-brand-500/20 animate-pulse'
                        }`}>
                          {wf.status}
                        </span>
                      </div>

                      {/* Progress Bar */}
                      <div className="w-full h-2 bg-slate-950 rounded-full overflow-hidden mt-4">
                        <div 
                          className={`h-full rounded-full transition-all duration-500 ${
                            wf.status === 'COMPLETED' ? 'bg-emerald-500' :
                            wf.status === 'FAILED' ? 'bg-rose-500' :
                            'bg-brand-500'
                          }`}
                          style={{ width: `${wf.progress}%` }}
                        />
                      </div>
                      <div className="flex justify-between text-xs text-slate-400 mt-2">
                        <span>Step progress</span>
                        <span className="font-semibold text-white">{wf.progress.toFixed(0)}%</span>
                      </div>
                    </div>
                  ))
                )}
              </div>
            </div>
          )}
        </main>
      ) : (
        /* 3. VIDEO SEARCH WORKSPACE (When video is selected) */
        <main className="flex-1 flex overflow-hidden">
          
          {/* Left panel: Video Player */}
          <div className="flex-1 flex flex-col p-6 bg-slate-950 border-r border-slate-800 overflow-y-auto">
            <div className="mb-4">
              <button 
                onClick={() => setSelectedMedia(null)}
                className="flex items-center gap-2 text-sm text-slate-400 hover:text-white transition-colors group cursor-pointer"
              >
                <ArrowLeft className="w-4 h-4 group-hover:-translate-x-0.5 transition-transform" /> Back to library
              </button>
            </div>

            <div className="flex-1 flex flex-col justify-center">
              <div className="relative aspect-video rounded-2xl overflow-hidden bg-black shadow-2xl border border-slate-800">
                <video 
                  ref={videoPlayerRef}
                  src={`${API_BASE}/api/video?path=${encodeURIComponent(selectedMedia.file_path)}`}
                  controls
                  className="w-full h-full"
                />
              </div>

              <div className="mt-6">
                <h2 className="text-xl font-bold text-white truncate" title={selectedMedia.file_name}>
                  {selectedMedia.file_name}
                </h2>
                <p className="text-xs text-slate-400 mt-1 truncate">{selectedMedia.file_path}</p>
                
                <div className="flex gap-6 mt-4 text-xs text-slate-400">
                  <div className="flex items-center gap-1.5">
                    <Clock className="w-4 h-4 text-slate-500" />
                    <span>Duration: <strong className="text-white">{formatDuration(selectedMedia.duration)}</strong></span>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <Database className="w-4 h-4 text-slate-500" />
                    <span>Size: <strong className="text-white">{formatSize(selectedMedia.file_size)}</strong></span>
                  </div>
                </div>
              </div>
            </div>
          </div>

          {/* Right panel: Semantic Search list */}
          <div className="w-[450px] flex flex-col bg-slate-900/50">
            
            {/* Search Header */}
            <div className="p-6 border-b border-slate-800">
              <h3 className="text-base font-bold text-white flex items-center gap-2">
                <Sparkles className="w-4.5 h-4.5 text-brand-400" /> AI Semantic Search
              </h3>
              <p className="text-xs text-slate-400 mt-1">Search naturally for any concept or sentence spoken in the video.</p>

              <form onSubmit={handleSearch} className="flex gap-2 mt-4">
                <div className="relative flex-1">
                  <Search className="absolute left-3 top-2.5 w-4.5 h-4.5 text-slate-500" />
                  <input 
                    type="text"
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="e.g. happy moments,ขอบคุณทุกคน..."
                    disabled={!ollamaStatus.running || !ollamaStatus.model_exists}
                    className="w-full bg-slate-950 border border-slate-800 focus:border-brand-500 rounded-xl pl-10 pr-4 py-2 text-sm text-white placeholder-slate-500 outline-none transition-colors disabled:opacity-50"
                  />
                </div>
                <button
                  type="submit"
                  disabled={searching || !searchQuery.trim() || !ollamaStatus.running || !ollamaStatus.model_exists}
                  className="px-4 bg-brand-500 hover:bg-brand-600 disabled:bg-slate-800 text-slate-950 disabled:text-slate-500 font-bold rounded-xl transition-colors cursor-pointer flex items-center justify-center"
                >
                  {searching ? <Loader2 className="w-4 h-4 animate-spin text-slate-500" /> : "Search"}
                </button>
              </form>
            </div>

            {/* Results Scroll List */}
            <div className="flex-1 overflow-y-auto p-6 space-y-4">
              {searching ? (
                <div className="h-48 flex flex-col items-center justify-center gap-2 text-slate-400">
                  <Loader2 className="w-6 h-6 animate-spin text-brand-500" />
                  Searching with local vectors...
                </div>
              ) : searchResults.length === 0 ? (
                <div className="h-48 flex flex-col items-center justify-center p-6 text-center text-slate-500 border border-dashed border-slate-800 rounded-2xl">
                  <div className="w-10 h-10 rounded-xl bg-slate-900 border border-slate-800 flex items-center justify-center text-slate-400 mb-3">
                    <Search className="w-5 h-5" />
                  </div>
                  <h4 className="text-sm font-semibold text-slate-300">No search results</h4>
                  <p className="text-xs text-slate-400 mt-1">Enter a query above to scan the video's transcripts using AI semantic matching.</p>
                </div>
              ) : (
                <div className="space-y-3">
                  <p className="text-xs text-slate-400 font-medium px-1 flex justify-between">
                    <span>Ranked Results ({searchResults.length})</span>
                    <span>Distance (Cosine)</span>
                  </p>
                  
                  {searchResults.map((res) => {
                    // Cosine Distance is 1 - Cosine Similarity
                    // A lower distance represents a better match
                    const scorePercentage = Math.round((1 - res.distance) * 100);
                    const roundedDistance = res.distance.toFixed(3);

                    return (
                      <div
                        key={res.transcript_id}
                        onClick={() => seekToSeconds(res.start_time)}
                        className="group bg-slate-900 border border-slate-800 hover:border-brand-500/40 p-4 rounded-xl cursor-pointer transition-all shadow hover:shadow-lg flex flex-col gap-2.5"
                      >
                        <div className="flex justify-between items-start gap-4">
                          <span className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-slate-950 border border-slate-800 text-[11px] font-semibold text-brand-400 group-hover:bg-brand-500/10 group-hover:text-brand-300 transition-colors">
                            <Clock className="w-3.5 h-3.5 text-brand-400" />
                            {formatDuration(res.start_time)} - {formatDuration(res.end_time)}
                          </span>

                          <span className="flex items-center gap-1 text-[11px] font-bold text-slate-400" title={`Cosine distance: ${roundedDistance}`}>
                            <Flame className="w-3.5 h-3.5 text-orange-500" />
                            {scorePercentage}% match
                          </span>
                        </div>

                        <p className="text-sm text-slate-200 line-clamp-3 group-hover:text-white transition-colors leading-relaxed">
                          {res.text}
                        </p>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>
        </main>
      )}

      {/* 4. COLLAPSIBLE LOGS DRAWER */}
      {showLogsDrawer && (
        <div className="h-64 bg-slate-900 border-t border-slate-800 flex flex-col z-50">
          <div className="px-6 py-2 bg-slate-950 border-b border-slate-800 flex items-center justify-between text-xs text-slate-400">
            <div className="flex items-center gap-2 font-mono">
              <Terminal className="w-4 h-4 text-brand-400" />
              <span className="font-bold text-slate-300">Go Sidecar Server Live Console</span>
              <span className="text-slate-500 truncate max-w-md">({logFilePath})</span>
            </div>
            <button 
              onClick={() => setShowLogsDrawer(false)}
              className="hover:text-white font-semibold cursor-pointer"
            >
              Close Console
            </button>
          </div>
          <div className="flex-1 overflow-y-auto p-4 font-mono text-[11px] bg-slate-950 text-slate-300 space-y-1 select-text selection:bg-brand-500/20">
            {sidecarLogs.length === 0 ? (
              <div className="text-slate-600 italic">No logs received yet. Perform some operations like importing or searching to see server logs.</div>
            ) : (
              sidecarLogs.map((log, index) => {
                let colorClass = "text-slate-300";
                if (log.includes("[STDERR]")) {
                  colorClass = "text-rose-400";
                } else if (log.includes("[SYSTEM]")) {
                  colorClass = "text-amber-400";
                }
                return (
                  <div key={index} className={`${colorClass} whitespace-pre-wrap leading-relaxed`}>
                    {log}
                  </div>
                );
              })
            )}
            <div ref={logsEndRef} />
          </div>
        </div>
      )}
    </div>
  );
}
