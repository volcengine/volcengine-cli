#!/usr/bin/env node

const assert = require("assert");
const { execFileSync, spawnSync } = require("child_process");
const fs = require("fs");
const os = require("os");
const path = require("path");

const {
  archiveNameForTarget,
  archiveURLForTarget,
  binaryNameForPlatform,
  checksumForArchive,
  createWindowsVeShim,
  defaultDownloadBaseURL,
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
  version,
  windowsArchiveEnv,
} = require("./install");
const pkg = require("./package.json");

const packagedVe = fs.readFileSync(path.join(__dirname, "bin", "ve"), "utf8");
assert.ok(packagedVe.startsWith("#!/usr/bin/env node"));

function withTempDir(fn) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "ve-npm-test-"));
  try {
    fn(dir);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

assert.strictEqual(pkg.bin.ve, "bin/ve");
assert.strictEqual(pkg.name, "@volcengine/cli");
assert.strictEqual(version, pkg.version);
assert.strictEqual(pkg.repository.url, "https://github.com/volcengine/volcengine-cli");
assert.strictEqual(defaultDownloadBaseURL, "https://cloudcache.volccdn.com/ve");
assert.strictEqual(shouldInstallSkills({}), true);
assert.strictEqual(shouldInstallSkills({ VOLCENGINE_CLI_SKIP_SKILLS: "1" }), false);
assert.strictEqual(shouldInstallSkills({ CI: "true" }), true);
assert.strictEqual(shouldInstallSkills({ CI: "1" }), true);
assert.strictEqual(shouldInstallProxyCLIs({}), false);
assert.strictEqual(
  shouldInstallProxyCLIs({ VOLCENGINE_CLI_INSTALL_PROXY_CLIS: "1" }),
  true
);
assert.strictEqual(
  shouldInstallProxyCLIs({ VOLCENGINE_CLI_INSTALL_PROXY_CLIS: "true" }),
  false
);
assert.strictEqual(binaryNameForPlatform("win32"), "ve.exe");
assert.strictEqual(binaryNameForPlatform("linux"), "ve");
assert.strictEqual(binaryNameForPlatform("darwin"), "ve");
assert.strictEqual(normalizeBaseURL("https://example.com/base///"), "https://example.com/base");
assert.deepStrictEqual(targetForPlatform("darwin", "arm64"), {
  platform: "darwin",
  arch: "arm64",
});
assert.deepStrictEqual(targetForPlatform("linux", "arm"), {
  platform: "linux",
  arch: "arm",
});
assert.deepStrictEqual(targetForPlatform("win32", "arm64"), {
  platform: "windows",
  arch: "arm64",
});
assert.strictEqual(targetForPlatform("win32", "arm"), null);
assert.strictEqual(
  archiveNameForTarget({ platform: "darwin", arch: "arm64" }, "1.2.3"),
  "volcengine-cli_1.2.3_darwin_arm64.zip"
);
assert.strictEqual(
  archiveURLForTarget(
    { platform: "linux", arch: "amd64" },
    "1.2.3",
    "https://bucket.example.com/releases///"
  ),
  "https://bucket.example.com/releases/v1.2.3/volcengine-cli_1.2.3_linux_amd64.zip"
);
assert.match(
  downloadErrorMessage(404, "https://example.com/missing.zip"),
  /\nPlease download Volcengine CLI from the official releases page: https:\/\/github\.com\/volcengine\/volcengine-cli\/releases/
);

const checksumContent = `
696221f4d866a9f194806057b234a9d1609aeaec347b4a6b315cbaa8592640eb  volcengine-cli_1.0.47_darwin_amd64.zip
fe04ac6269206520c97197601e8174917e66eaea34ddafdbd1565e81de62e54a  ./volcengine-cli_1.0.47_darwin_arm64.zip
`;
const checksumEntries = parseChecksum(checksumContent);
assert.strictEqual(checksumEntries.length, 2);
assert.deepStrictEqual(checksumEntries[0], {
  hash: "696221f4d866a9f194806057b234a9d1609aeaec347b4a6b315cbaa8592640eb",
  filename: "volcengine-cli_1.0.47_darwin_amd64.zip",
});
assert.strictEqual(
  checksumForArchive(checksumContent, "volcengine-cli_1.0.47_darwin_amd64.zip"),
  "696221f4d866a9f194806057b234a9d1609aeaec347b4a6b315cbaa8592640eb"
);
assert.strictEqual(
  checksumForArchive(checksumContent, "volcengine-cli_1.0.47_darwin_arm64.zip"),
  "fe04ac6269206520c97197601e8174917e66eaea34ddafdbd1565e81de62e54a"
);
assert.throws(
  () => parseChecksum("not-a-checksum  volcengine-cli_1.0.47_linux_amd64.zip"),
  /Invalid checksum line 1/
);
assert.throws(
  () => checksumForArchive(checksumContent, "volcengine-cli_1.0.47_linux_amd64.zip"),
  /Checksum entry not found/
);
assert.strictEqual(
  sha256(Buffer.from("abc")),
  "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
);

withTempDir((dir) => {
  const checksumPath = path.join(dir, "checksum");
  const archiveData = Buffer.from("archive-data");
  const archiveName = "volcengine-cli_1.2.3_linux_amd64.zip";
  const expected = sha256(archiveData);

  fs.writeFileSync(checksumPath, `${expected}  ${archiveName}\n`);
  assert.strictEqual(verifyArchiveChecksum(archiveData, archiveName, checksumPath), expected);

  fs.writeFileSync(checksumPath, `${"0".repeat(64)}  ${archiveName}\n`);
  assert.throws(
    () => verifyArchiveChecksum(archiveData, archiveName, checksumPath),
    /official releases page: https:\/\/github\.com\/volcengine\/volcengine-cli\/releases/
  );
});

const parentEnv = { psMODULEpath: "pwsh7-modules", Path: "tools" };
assert.deepStrictEqual(windowsArchiveEnv(parentEnv, "release.zip", "target"), {
  Path: "tools",
  VOLCENGINE_CLI_INSTALL_ZIP: "release.zip",
  VOLCENGINE_CLI_INSTALL_DEST: "target",
});
assert.strictEqual(parentEnv.psMODULEpath, "pwsh7-modules");

if (process.platform === "win32") {
  withTempDir((dir) => {
    const destination = path.join(dir, "O'Brien [预览]");
    fs.mkdirSync(destination);

    // ZIP 仅含 ve.exe，内容为 ok，测试解压时无需联网或运行其中的文件。
    const zipPath = path.join(destination, "release [amd64].zip");
    const zip = Buffer.from(
      "UEsDBBQAAAAAAHBZlV1H3dx5AgAAAAIAAAAGAAAAdmUuZXhlb2tQSwECFAAUAAAAAABwWZVdR93c" +
        "eQIAAAACAAAABgAAAAAAAAAAAAAAAAAAAAAAdmUuZXhlUEsFBgAAAAABAAEANAAAACYAAAAAAA==",
      "base64"
    );
    fs.writeFileSync(zipPath, zip);

    // 精简 PATH 的终端仍应通过系统目录启动 Windows PowerShell。
    const system32 = path.join(process.env.SystemRoot, "System32");
    extractWindowsArchive(zipPath, destination, (command, args, options) => {
      assert.ok(path.isAbsolute(command));
      for (const name of Object.keys(options.env)) {
        if (name.toLowerCase() === "path") {
          options.env[name] = system32;
        }
      }
      return execFileSync(command, args, options);
    });
    assert.strictEqual(fs.readFileSync(path.join(destination, "ve.exe"), "utf8"), "ok");

    fs.writeFileSync(zipPath, "not a zip");
    assert.throws(
      () => extractWindowsArchive(zipPath, destination),
      (error) => {
        assert.ok(error.status > 0);
        const diagnostic = error.stderr.toString().trim();
        return diagnostic.length > 0 && error.message.includes(diagnostic);
      }
    );

    // 同一目录内重试应覆盖旧文件，支持 npm rebuild 等重装流程。
    fs.writeFileSync(path.join(destination, "ve.exe"), "old");
    fs.writeFileSync(zipPath, zip);

    // 模拟 5.1 启动后优先搜索用户安装的同名模块，避免修改机器的模块目录。
    const userModule = path.join(dir, "Microsoft.PowerShell.Archive");
    fs.mkdirSync(userModule);
    fs.writeFileSync(
      path.join(userModule, "Microsoft.PowerShell.Archive.psm1"),
      "function Expand-Archive { throw 'Unexpected user Archive module' }"
    );
    extractWindowsArchive(zipPath, destination, (command, args, options) => {
      const systemModules = path.join(system32, "WindowsPowerShell", "v1.0", "Modules");
      options.env.PSModulePath = [dir, systemModules].join(path.delimiter);
      return execFileSync(command, args, options);
    });
    assert.strictEqual(fs.readFileSync(path.join(destination, "ve.exe"), "utf8"), "ok");
  });
}

withTempDir((dir) => {
  const binDir = path.join(dir, "bin");
  fs.mkdirSync(binDir, { recursive: true });

  const exePath = path.join(binDir, "ve.exe");
  // 用当前 Node 作为可执行夹具，Windows 和 Unix 都能验证参数及退出码透传。
  if (process.platform === "win32") {
    fs.copyFileSync(process.execPath, exePath);
  } else {
    fs.symlinkSync(process.execPath, exePath);
  }

  createWindowsVeShim(binDir);

  const shimPath = path.join(binDir, "ve");
  assert.ok(fs.existsSync(shimPath), "Windows npm entry bin/ve should exist");

  const probe = "console.log(JSON.stringify(process.argv.slice(1))); process.exit(7);";
  const result = spawnSync(process.execPath, [shimPath, "-e", probe, "arg 1", "arg2"], {
    encoding: "utf8",
  });
  assert.strictEqual(result.status, 7);
  assert.deepStrictEqual(JSON.parse(result.stdout), ["arg 1", "arg2"]);
});

withTempDir((dir) => {
  const binPath = path.join(dir, "bin", "ve");
  fs.mkdirSync(path.dirname(binPath), { recursive: true });
  fs.writeFileSync(binPath, "binary");
  const calls = [];
  const warnings = [];
  const ok = runSkillsInstall(binPath, {
    env: {},
    execFileSync(command, args, options) {
      calls.push({ command, args, options });
    },
    warn(message) {
      warnings.push(message);
    },
  });
  assert.strictEqual(ok, true);
  assert.strictEqual(warnings.length, 0);
  assert.strictEqual(calls.length, 1);
  assert.strictEqual(calls[0].command, binPath);
  assert.deepStrictEqual(calls[0].args, ["skills", "update"]);
  assert.deepStrictEqual(calls[0].options.env, {});
});

withTempDir((dir) => {
  const warnings = [];
  const ok = runSkillsInstall(path.join(dir, "ve"), {
    env: {},
    execFileSync() {
      throw new Error("skill install failed");
    },
    warn(message) {
      warnings.push(message);
    },
  });
  assert.strictEqual(ok, false);
  assert.strictEqual(warnings.length, 1);
  assert.match(warnings[0], /CLI installation succeeded/);
  assert.match(warnings[0], /ve skills update/);
});

assert.strictEqual(
  runSkillsInstall("/does/not/matter", {
    env: { VOLCENGINE_CLI_SKIP_SKILLS: "1" },
    execFileSync() {
      throw new Error("must not run");
    },
    warn() {},
  }),
  true
);

withTempDir((dir) => {
  const calls = [];
  const warnings = [];
  const binPath = path.join(dir, "ve");
  const ok = runProxyCLIInstall(binPath, {
    env: { VOLCENGINE_CLI_INSTALL_PROXY_CLIS: "1" },
    execFileSync(command, args, options) {
      calls.push({ command, args, options });
    },
    warn(message) {
      warnings.push(message);
    },
  });
  assert.strictEqual(ok, true);
  assert.strictEqual(warnings.length, 0);
  assert.strictEqual(calls.length, 2);
  assert.strictEqual(calls[0].command, binPath);
  assert.deepStrictEqual(calls[0].args, ["proxycli", "upgrade", "arkcli", "--yes"]);
  assert.deepStrictEqual(calls[1].args, ["proxycli", "upgrade", "tosutil", "--yes"]);
  assert.strictEqual(calls[0].options.timeout, 600000);
});

withTempDir((dir) => {
  const warnings = [];
  const ok = runProxyCLIInstall(path.join(dir, "ve"), {
    env: { VOLCENGINE_CLI_INSTALL_PROXY_CLIS: "1" },
    execFileSync() {
      throw new Error("proxy install failed");
    },
    warn(message) {
      warnings.push(message);
    },
  });
  assert.strictEqual(ok, false);
  assert.strictEqual(warnings.length, 2);
  assert.match(warnings[0], /Volcengine CLI installation succeeded/);
  assert.match(warnings[0], /ve proxycli upgrade/);
});

assert.strictEqual(
  runProxyCLIInstall("/does/not/matter", {
    env: {},
    execFileSync() {
      throw new Error("must not run");
    },
    warn() {},
  }),
  true
);

console.log("install tests passed");
