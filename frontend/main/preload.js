const { contextBridge, ipcRenderer } = require('electron');

contextBridge.exposeInMainWorld('electron', {
  selectVideoFile: () => ipcRenderer.invoke('select-video-file'),
  getBackendPort: () => ipcRenderer.invoke('get-backend-port'),
  openLogFolder: () => ipcRenderer.invoke('open-log-folder'),
  getLogFilePath: () => ipcRenderer.invoke('get-log-file-path'),
  onSidecarLog: (callback) => ipcRenderer.on('sidecar-log', (event, data) => callback(data))
});
