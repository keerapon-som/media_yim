const { app, BrowserWindow, dialog, ipcMain, shell } = require('electron');
const path = require('path');
const { spawn } = require('child_process');
const http = require('http');
const fs = require('fs');

let mainWindow;
let goBackendProcess;
const BACKEND_PORT = '8080';

function startGoBackend() {
  const isDev = !app.isPackaged;
  const projectRoot = path.join(__dirname, '..', '..');
  
  let binPath;
  let args = ['-port', BACKEND_PORT];

  if (isDev) {
    // In dev, run the sidecar we compiled in the project root
    binPath = path.join(projectRoot, 'media_yim_sidecar');
  } else {
    // In production, run from the unpacked resources folder
    const binaryName = process.platform === 'win32' ? 'media_yim_sidecar.exe' : 'media_yim_sidecar';
    binPath = path.join(process.resourcesPath, 'bin', binaryName);
  }

  // Set AppData path
  const appDataPath = path.join(app.getPath('userData'), 'media_yim_data');
  args.push('-appdata', appDataPath);

  // Set up log file
  const logDir = app.getPath('userData');
  const logFilePath = path.join(logDir, 'media_yim_sidecar.log');
  console.log(`Writing sidecar logs to: ${logFilePath}`);
  const logStream = fs.createWriteStream(logFilePath, { flags: 'a' });

  // Write a separator line for the new session
  logStream.write(`\n--- NEW SESSION STARTED AT ${new Date().toISOString()} ---\n`);

  console.log(`Spawning Go sidecar: ${binPath} with args: ${args.join(' ')}`);

  goBackendProcess = spawn(binPath, args, {
    cwd: isDev ? projectRoot : path.dirname(binPath),
    env: { ...process.env }
  });

  goBackendProcess.stdout.on('data', (data) => {
    const str = data.toString();
    console.log(`[Go Sidecar STDOUT]: ${str.trim()}`);
    logStream.write(`[STDOUT] ${str}`);
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.webContents.send('sidecar-log', `[STDOUT] ${str}`);
    }
  });

  goBackendProcess.stderr.on('data', (data) => {
    const str = data.toString();
    console.error(`[Go Sidecar STDERR]: ${str.trim()}`);
    logStream.write(`[STDERR] ${str}`);
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.webContents.send('sidecar-log', `[STDERR] ${str}`);
    }
  });

  goBackendProcess.on('close', (code) => {
    const closedMsg = `Go sidecar exited with code ${code}\n`;
    console.log(closedMsg.trim());
    logStream.write(closedMsg);
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.webContents.send('sidecar-log', `[SYSTEM] ${closedMsg}`);
    }
    logStream.end();
  });
}

function stopGoBackend() {
  if (goBackendProcess) {
    console.log('Sending shutdown request to Go backend...');
    
    // We try to request clean HTTP shutdown first
    const req = http.request({
      hostname: '127.0.0.1',
      port: BACKEND_PORT,
      path: '/api/shutdown',
      method: 'POST'
    }, (res) => {
      console.log('Backend shutdown endpoint responded');
      goBackendProcess.kill('SIGTERM');
    });

    req.on('error', (err) => {
      console.error('Failed to request backend HTTP shutdown, killing process directly:', err);
      goBackendProcess.kill('SIGKILL');
    });

    req.end();
  }
}

function createWindow() {
  mainWindow = new BrowserWindow({
    width: 1200,
    height: 800,
    title: "Media Yim (มีรอยยิ้ม)",
    backgroundColor: '#020617',
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      webSecurity: true // standard security, we use HTTP serving from Go backend for video streaming
    }
  });

  const isDev = !app.isPackaged;
  if (isDev) {
    mainWindow.loadURL('http://localhost:5173');
    mainWindow.webContents.openDevTools();
  } else {
    mainWindow.loadFile(path.join(__dirname, '..', 'dist', 'index.html'));
  }

  mainWindow.on('closed', () => {
    mainWindow = null;
  });
}

// IPC Handlers
ipcMain.handle('get-backend-port', () => {
  return BACKEND_PORT;
});

ipcMain.handle('open-log-folder', async () => {
  const logFilePath = path.join(app.getPath('userData'), 'media_yim_sidecar.log');
  if (fs.existsSync(logFilePath)) {
    shell.showItemInFolder(logFilePath);
    return true;
  } else {
    shell.openPath(app.getPath('userData'));
    return false;
  }
});

ipcMain.handle('get-log-file-path', () => {
  return path.join(app.getPath('userData'), 'media_yim_sidecar.log');
});

ipcMain.handle('select-video-file', async () => {
  if (!mainWindow) return null;
  
  const result = await dialog.showOpenDialog(mainWindow, {
    title: 'Select Video File',
    properties: ['openFile'],
    filters: [
      { name: 'Videos', extensions: ['mp4', 'mkv', 'avi', 'mov'] }
    ]
  });

  if (result.canceled || result.filePaths.length === 0) {
    return null;
  }

  return result.filePaths[0];
});

app.on('ready', () => {
  startGoBackend();
  createWindow();
});

app.on('window-all-closed', () => {
  stopGoBackend();
  if (process.platform !== 'darwin') {
    app.quit();
  }
});

app.on('activate', () => {
  if (mainWindow === null) {
    createWindow();
  }
});

app.on('will-quit', () => {
  stopGoBackend();
});
