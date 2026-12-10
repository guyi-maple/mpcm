const { readFileSync } = require("node:fs");
const { createRequire } = require("node:module");
const { join } = require("node:path");

async function main() {
  // 从配置的工具目录解析依赖，扫描时仅读取 Go 进程提供的源码和规则。
  const localRequire = createRequire(join(process.cwd(), "package.json"));
  const { ESLint } = localRequire("eslint");
  const ts = localRequire("typescript-eslint");
  const input = JSON.parse(readFileSync(0, "utf8"));
  const path = join(process.cwd(), input.filename);
  const eslint = new ESLint({
    overrideConfigFile: true,
    allowInlineConfig: false,
    ignore: false,
    fix: false,
    overrideConfig: {
      files: ["**/*.ts", "**/*.tsx"],
      languageOptions: { parser: ts.parser },
      plugins: { "@typescript-eslint": ts.plugin },
      rules: input.rules,
    },
  });
  const results = await eslint.lintText(input.source, { filePath: path, warnIgnored: true });
  if (results.length !== 1 || results[0].filePath !== path) {
    throw new Error("ESLint did not report the requested file");
  }
  process.stdout.write(JSON.stringify(results[0].messages));
}

main().catch((error) => {
  console.error(error.message);
  process.exitCode = 1;
});
