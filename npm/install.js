#!/usr/bin/env node

const { execFileSync, execSync } = require("child_process");
const crypto = require("crypto");
const https = require("https");
const fs = require("fs");
const path = require("path");

const VERSION = require("./package.json").version;
const DEFAULT_DOWNLOAD_BASE_URL = "https://cloudcache.volccdn.com/ve";
const CHECKSUM_PATH = path.join(__dirname, "checksum");
const OFFICIAL_RELEASES_URL = "https://github.com/volcengine/volcengine-cli/releases";
const DOWNLOAD_BASE_URL = normalizeBaseURL(
  process.env.VOLCENGINE_CLI_DOWNLOAD_BASE_URL || DEFAULT_DOWNLOAD_BASE_URL
);

const PLATFORM_MAP = {
  darwin: "darwin",
  linux: "linux",
  win32: "windows",
  freebsd: "freebsd",
};

const ARCH_MAP = {
  x64: "amd64",
  arm64: "arm64",
  ia32: "386",
  arm: "arm",
};

const SUPPORTED_TARGETS = {
  darwin: ["amd64", "arm64"],
  linux: ["amd64", "386", "arm", "arm64"],
  freebsd: ["amd64", "386", "arm", "arm64"],
  windows: ["amd64", "386", "arm64"],
};

function normalizeBaseURL(url) {
  return String(url || "").replace(/\/+$/, "");
}

function binaryNameForPlatform(platform) {
  return platform === "win32" ? "ve.exe" : "ve";
}

function targetForPlatform(platform, arch) {
  const targetPlatform = PLATFORM_MAP[platform];
  const targetArch = ARCH_MAP[arch];

  if (!targetPlatform || !targetArch) {
    return null;
  }

  const supportedArchs = SUPPORTED_TARGETS[targetPlatform] || [];
  if (supportedArchs.indexOf(targetArch) === -1) {
    return null;
  }

  return {
    platform: targetPlatform,
    arch: targetArch,
  };
}

function archiveNameForTarget(target, version) {
  return `volcengine-cli_${version}_${target.platform}_${target.arch}.zip`;
}

function archiveURLForTarget(target, version, downloadBaseURL) {
  const baseURL = normalizeBaseURL(downloadBaseURL);
  return `${baseURL}/v${version}/${archiveNameForTarget(target, version)}`;
}

function sha256(data) {
  return crypto.createHash("sha256").update(data).digest("hex");
}

function archiveBasename(filename) {
  return String(filename || "").split(/[\\/]/).pop();
}

function parseChecksum(content) {
  const entries = [];
  String(content || "")
    .split(/\r?\n/)
    .forEach((line, index) => {
      const trimmed = line.trim();
      if (!trimmed) {
        return;
      }

      const match = trimmed.match(/^([a-fA-F0-9]{64})\s+\*?(.+)$/);
      if (!match) {
        throw new Error(`Invalid checksum line ${index + 1}`);
      }

      entries.push({
        hash: match[1].toLowerCase(),
        filename: match[2],
      });
    });
  return entries;
}

function checksumForArchive(content, archiveName) {
  const match = parseChecksum(content).find(
    (entry) => entry.filename === archiveName || archiveBasename(entry.filename) === archiveName
  );

  if (!match) {
    throw new Error(`Checksum entry not found for ${archiveName}`);
  }

  return match.hash;
}

function verifyArchiveChecksum(data, archiveName, checksumPath = CHECKSUM_PATH) {
  let checksumContent;
  try {
    checksumContent = fs.readFileSync(checksumPath, "utf8");
  } catch (err) {
    if (err && err.code === "ENOENT") {
      throw new Error(`Checksum file not found: ${checksumPath}`);
    }
    throw err;
  }

  const expected = checksumForArchive(checksumContent, archiveName);
  const actual = sha256(data);

  if (actual !== expected) {
    throw new Error(
      `Checksum mismatch for ${archiveName}: expected ${expected}, got ${actual}. ` +
        `The downloaded archive may have been tampered with. ` +
        `Please download Volcengine CLI from the official releases page: ${OFFICIAL_RELEASES_URL}`
    );
  }

  return actual;
}

function downloadErrorMessage(statusCode, url) {
  return (
    `Download failed: HTTP ${statusCode} for ${url}. ` +
    `\nPlease download Volcengine CLI from the official releases page: ${OFFICIAL_RELEASES_URL}`
  );
}

function createWindowsVeShim(binDir) {
  const shimPath = path.join(binDir, "ve");
  const shim = `#!/usr/bin/env node

const { spawnSync } = require("child_process");
const path = require("path");

const exePath = path.join(__dirname, "ve.exe");
const result = spawnSync(exePath, process.argv.slice(2), { stdio: "inherit" });

if (result.error) {
  console.error(result.error.message);
  process.exit(1);
}

process.exit(result.status === null ? 1 : result.status);
`;

  fs.writeFileSync(shimPath, shim);
  fs.chmodSync(shimPath, 0o755);
}

function download(url) {
  return new Promise((resolve, reject) => {
    const follow = (url) => {
      https.get(url, (res) => {
        if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
          follow(res.headers.location);
          return;
        }
        if (res.statusCode !== 200) {
          reject(new Error(downloadErrorMessage(res.statusCode, url)));
          return;
        }
        const chunks = [];
        res.on("data", (chunk) => chunks.push(chunk));
        res.on("end", () => resolve(Buffer.concat(chunks)));
        res.on("error", reject);
      }).on("error", reject);
    };
    follow(url);
  });
}

function shouldInstallSkills(env) {
  env = env || {};
  return env.VOLCENGINE_CLI_SKIP_SKILLS !== "1";
}

function shouldInstallProxyCLIs(env) {
  env = env || {};
  return env.VOLCENGINE_CLI_INSTALL_PROXY_CLIS === "1";
}

function runSkillsInstall(binPath, deps) {
  deps = deps || {};
  const env = deps.env || process.env;
  const run = deps.execFileSync || execFileSync;
  const warn = deps.warn || console.warn;
  if (!shouldInstallSkills(env)) {
    return true;
  }
  try {
    run(binPath, ["skills", "update"], {
      stdio: "inherit",
      timeout: 120000,
      env,
    });
    return true;
  } catch (err) {
    warn(
      `Volcengine CLI installation succeeded, but Skill installation was skipped: ${
        (err && err.message) || err
      }. Run \`ve skills update\` to retry.`
    );
    return false;
  }
}

function runProxyCLIInstall(binPath, deps) {
  deps = deps || {};
  const env = deps.env || process.env;
  const run = deps.execFileSync || execFileSync;
  const warn = deps.warn || console.warn;
  if (!shouldInstallProxyCLIs(env)) {
    return true;
  }
  // Keep opt-in preinstallation fixed even as the catalog grows or the user
  // has other managed tools. Each failure is independent.
  let success = true;
  for (const tool of ["arkcli", "tosutil"]) {
    try {
      run(binPath, ["proxycli", "upgrade", tool, "--yes"], {
        stdio: "inherit",
        timeout: 600000,
        env,
      });
    } catch (err) {
      success = false;
      warn(
        `Volcengine CLI installation succeeded, but ${tool} installation failed: ${
          (err && err.message) || err
        }. Run \`ve proxycli upgrade ${tool} --yes\` to retry.`
      );
    }
  }
  return success;
}

// npm 从 pwsh 启动时会把 7.x 的模块目录传给 Windows PowerShell 5.1。
// 仅在解压子进程中移除该变量，让 5.1 重建搜索路径。Windows 环境变量名不区分大小写。
function windowsArchiveEnv(parentEnv, zipPath, destination) {
  const env = {
    ...parentEnv,
    VOLCENGINE_CLI_INSTALL_ZIP: zipPath,
    VOLCENGINE_CLI_INSTALL_DEST: destination,
  };
  for (const name of Object.keys(env)) {
    if (name.toLowerCase() === "psmodulepath") {
      delete env[name];
    }
  }
  return env;
}

function extractWindowsArchive(zipPath, destination) {
  // 路径作为数据传入，避免空格、单引号或方括号被命令解释。
  // 遇到解压错误立即退出，execFileSync 会把 PowerShell 的 stderr 带给安装入口。
  execFileSync(
    "powershell.exe",
    [
      "-NoProfile",
      "-NonInteractive",
      "-Command",
      "$ErrorActionPreference = 'Stop'; " +
        // 5.1 会把目标路径当作通配符解析，显式传入转义后的绝对路径。
        "$dest = [System.Management.Automation.WildcardPattern]::Escape($env:VOLCENGINE_CLI_INSTALL_DEST); " +
        "Expand-Archive -LiteralPath $env:VOLCENGINE_CLI_INSTALL_ZIP -DestinationPath $dest -Force",
    ],
    { env: windowsArchiveEnv(process.env, zipPath, destination), stdio: "pipe" }
  );
}

async function install() {
  const target = targetForPlatform(process.platform, process.arch);

  if (!target) {
    console.error(`Unsupported platform: ${process.platform} ${process.arch}`);
    process.exit(1);
  }

  const zipName = archiveNameForTarget(target, VERSION);
  const url = archiveURLForTarget(target, VERSION, DOWNLOAD_BASE_URL);
  const binDir = path.join(__dirname, "bin");
  const isWindows = process.platform === "win32";
  const binaryName = binaryNameForPlatform(process.platform);
  const binPath = path.join(binDir, binaryName);

  fs.mkdirSync(binDir, { recursive: true });
  console.log(`Downloading ${zipName}...`);

  const data = await download(url);
  verifyArchiveChecksum(data, zipName);

  const tmpDir = path.join(__dirname, ".tmp");
  const zipPath = path.join(tmpDir, zipName);

  fs.mkdirSync(tmpDir, { recursive: true });
  fs.writeFileSync(zipPath, data);

  try {
    if (isWindows) {
      extractWindowsArchive(zipPath, tmpDir);
    } else {
      execSync(`unzip -o -q "${zipPath}" -d "${tmpDir}"`, { stdio: "pipe" });
    }

    const extracted = fs.readdirSync(tmpDir);
    const veBinary = extracted.find((f) => f === "ve" || f === "ve.exe");

    if (!veBinary) {
      console.error("Could not find 've' binary in zip archive. Found:", extracted);
      process.exit(1);
    }

    fs.copyFileSync(path.join(tmpDir, veBinary), binPath);

    if (isWindows) {
      createWindowsVeShim(binDir);
    } else {
      fs.chmodSync(binPath, 0o755);
    }

    if (process.platform === "darwin") {
      try {
        execSync(`xattr -d com.apple.quarantine "${binPath}"`, { stdio: "pipe" });
      } catch (_) {
        // Attribute may not exist, ignore.
      }
    }

    console.log(`Volcengine CLI v${VERSION} installed for ${target.platform}/${target.arch}`);
    runSkillsInstall(binPath);
    runProxyCLIInstall(binPath);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

if (require.main === module) {
  install().catch((err) => {
    console.error("Installation failed:", err.message);
    process.exit(1);
  });
}

module.exports = {
  archiveNameForTarget,
  archiveURLForTarget,
  binaryNameForPlatform,
  checksumForArchive,
  createWindowsVeShim,
  defaultDownloadBaseURL: DEFAULT_DOWNLOAD_BASE_URL,
  downloadErrorMessage,
  extractWindowsArchive,
  normalizeBaseURL,
  parseChecksum,
  runProxyCLIInstall,
  runSkillsInstall,
  sha256,
  shouldInstallProxyCLIs,
  shouldInstallSkills,
  targetForPlatform,
  verifyArchiveChecksum,
  version: VERSION,
  windowsArchiveEnv,
};
