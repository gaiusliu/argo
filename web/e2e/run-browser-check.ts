import { spawn, type ChildProcess, type SpawnOptions } from "node:child_process";
import { fileURLToPath } from "node:url";
import { setTimeout as delay } from "node:timers/promises";
import { chromium, type Browser, type Page } from "playwright-core";

export async function runBrowserCheck(modelScript: URL, check: (page: Page, fixtureOutput: string) => Promise<void>) {
  const [argodExecutable, port = "14091"] = process.argv.slice(2);
  if (!argodExecutable) {
    throw new Error(`Usage: node --experimental-strip-types ${process.argv[1]} <WSL argod path> [API port]`);
  }

  const api = `http://127.0.0.1:${port}`;
  const web = "http://127.0.0.1:15173";
  const children: ChildProcess[] = [];
  let browser: Browser | undefined;

  function run(file: string, args: string[], options?: SpawnOptions) {
    const child = spawn(file, args, { windowsHide: true, ...options });
    child.on("error", (error) => console.error(error));
    child.stdout?.on("data", (chunk) => console.log(chunk.toString().trim()));
    child.stderr?.on("data", (chunk) => {
      const line = chunk.toString().trim();
      if (!line.includes("\0")) console.error(line);
    });
    children.push(child);
    return child;
  }

  try {
    const fixture = run("wsl.exe", [
      "--distribution", "Ubuntu-24.04", "--cd", wslPath(new URL("../../", import.meta.url)), "--",
      "env", `ARGO_TEST_API_PORT=${port}`, "timeout", "55s",
      "node", "--experimental-strip-types", wslPath(modelScript), argodExecutable,
    ]);
    let fixtureOutput = "";
    fixture.stdout?.on("data", (chunk) => { fixtureOutput += chunk.toString(); });
    await waitForServer(`${api}/voyage/list`, fixture);

    const vite = run(process.execPath, ["node_modules/vite/bin/vite.js", "--port", "15173", "--strictPort"], {
      cwd: new URL("../", import.meta.url),
      env: { ...process.env, ARGO_WEB_API_TARGET: api },
    });
    await waitForServer(web, vite);

    const edge = process.env.ARGO_TEST_BROWSER === "edge";
    browser = await chromium.launch({
      executablePath: edge ? "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe"
        : "C:/Program Files/Google/Chrome/Application/chrome.exe",
      chromiumSandbox: true,
    });
    console.log(`Browser: ${edge ? "Edge" : "Chrome"} ${browser.version()}`);
    const page = await browser.newPage();
    page.on("pageerror", (error) => console.error(error));
    await page.goto(web);
    await check(page, fixtureOutput);
  } finally {
    try {
      await browser?.close();
    } finally {
      for (const child of children.reverse()) child.kill();
    }
  }
}

function wslPath(location: URL) {
  const windowsPath = fileURLToPath(location);
  return `/mnt/${windowsPath[0].toLowerCase()}${windowsPath.slice(2).replaceAll("\\", "/")}`;
}

async function waitForServer(url: string, child: ChildProcess) {
  for (let attempt = 0; attempt < 60; attempt++) {
    if (child.exitCode !== null) throw new Error(`Service for ${url} exited with ${child.exitCode}`);
    try {
      if ((await fetch(url, { signal: AbortSignal.timeout(500) })).ok) return;
    } catch {
      // The service may still be starting.
    }
    await delay(200);
  }
  throw new Error(`${url} did not respond`);
}
