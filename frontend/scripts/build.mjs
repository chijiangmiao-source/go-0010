import { mkdir, readFile, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const webDist = resolve(root, "..", "internal", "web", "dist");
const frontendDist = resolve(root, "dist");

const source = await readFile(resolve(root, "src", "main.ts"), "utf8");
const css = await readFile(resolve(root, "src", "styles.css"), "utf8");
const js = source
  .replace(/: HTMLElement/g, "")
  .replace(/: HTMLTextAreaElement/g, "")
  .replace(/: HTMLInputElement/g, "")
  .replace(/: string/g, "")
  .replace(/: unknown/g, "")
  .replace(/Promise<void>/g, "Promise");

const html = `<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>射电瞬态候选复核</title>
    <link rel="stylesheet" href="/styles.css">
  </head>
  <body>
    <main>
      <section class="toolbar">
        <div>
          <h1>射电瞬态候选复核</h1>
          <p id="status">等待后端状态</p>
          <p id="health">正在读取实时统计</p>
        </div>
        <button id="load-demo" type="button">载入样例</button>
      </section>
      <section class="workspace">
        <textarea id="payload" spellcheck="false"></textarea>
        <aside>
          <button id="import" type="button">导入观测</button>
          <button id="create" type="button">创建并轮询任务</button>
          <button id="cancel" type="button">取消任务</button>
          <button id="review" type="button">提交保留判定</button>
          <select id="export-kind">
            <option value="candidates">候选</option>
            <option value="handoff">交接包</option>
            <option value="events">事件</option>
          </select>
          <button id="export" type="button">下载导出</button>
        </aside>
      </section>
      <pre id="output"></pre>
    </main>
    <script src="/app.js" type="module"></script>
  </body>
</html>`;

await mkdir(frontendDist, { recursive: true });
await mkdir(webDist, { recursive: true });
for (const dist of [frontendDist, webDist]) {
  await writeFile(resolve(dist, "index.html"), html);
  await writeFile(resolve(dist, "styles.css"), css);
  await writeFile(resolve(dist, "app.js"), js);
}
