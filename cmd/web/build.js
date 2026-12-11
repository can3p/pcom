// Builds the frontend into dist/ with esbuild; Sass compiles the styles.
//
//   node build.js                 development: readable names, inline source maps
//   node build.js --production    minified, content-hashed names, linked source maps
//   node build.js --watch         development, rebuilding on every change
//
// dist/manifest.json maps each asset name the app asks for (static_asset in
// the templates, notes_sw.js in Go) to its path under dist:
//
//   main.js, main.css   every page's script and stylesheet
//   capture.js          the notes capture page's script instead of main.js
//   notes_sw.js         the capture page's service worker, which the app serves
//                       at /controls/notes/sw.js
//   fonts/<file>        the fonts the stylesheet loads, for preloads
//   static/<file>       client/static/*, always content-hashed
//
// main.js is an ES module (the templates load it with type="module") so a
// large controller can `await import()` the rest of its code, a chunk under
// js/ that loads relative to main.js, from wherever dist is served. The
// capture page's script and the service worker are single files.
//
// PCOM_READY_FILE (set by the `assets` compose service): touched after every
// build that wrote the manifest, so the service's healthcheck reports ready
// only once this run has written dist/manifest.json.

import crypto from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import * as esbuild from "esbuild"
import * as sass from "sass"

const production = process.argv.includes("--production")
const watch = process.argv.includes("--watch")
const outdir = "dist"
const controllersDir = path.resolve("client/js/controllers")

// manifest keys of the entry points
const entryKeys = {
  "client/js/index.js": "main.js",
  "client/scss/index.scss": "main.css",
  "client/js/capture.js": "capture.js",
  "client/js/notes/sw.js": "notes_sw.js",
}

// sassPlugin compiles .scss with Sass and hands the CSS to esbuild, which
// resolves its url()s (the fonts) and minifies it.
const sassPlugin = {
  name: "sass",
  setup(build) {
    build.onLoad({ filter: /\.scss$/ }, (args) => {
      try {
        const result = sass.compile(args.path, {
          sourceMap: !production,
          sourceMapIncludeSources: true,
        })
        let contents = result.css

        if (result.sourceMap) {
          const map = Buffer.from(JSON.stringify(result.sourceMap)).toString("base64")
          contents += `\n/*# sourceMappingURL=data:application/json;base64,${map} */\n`
        }

        return {
          contents,
          loader: "css",
          resolveDir: path.dirname(args.path),
          watchFiles: result.loadedUrls.filter((u) => u.protocol === "file:").map((u) => u.pathname),
        }
      } catch (err) {
        return { errors: [{ text: err.message }] }
      }
    })
  },
}

// controllersPlugin serves `import controllers from "stimulus:controllers"`:
// every client/js/controllers/**/<name>_controller.js, registered as <name>
// with _ turned into - and / into --, the identifiers Stimulus's own
// definitionsFromContext gives.
const controllersPlugin = {
  name: "stimulus-controllers",
  setup(build) {
    build.onResolve({ filter: /^stimulus:controllers$/ }, (args) => ({ path: args.path, namespace: "stimulus" }))
    build.onLoad({ filter: /.*/, namespace: "stimulus" }, () => {
      const files = fs
        .readdirSync(controllersDir, { recursive: true })
        .filter((f) => /[_-]controller\.js$/.test(f))
        .sort()
      const imports = files.map((f, i) => `import c${i} from "./${f.split(path.sep).join("/")}"`)
      const defs = files.map((f, i) => {
        const id = f.split(path.sep).join("/").replace(/[_-]controller\.js$/, "").replaceAll("_", "-").replaceAll("/", "--")
        return `  { identifier: ${JSON.stringify(id)}, controllerConstructor: c${i} },`
      })

      return {
        contents: `${imports.join("\n")}\nexport default [\n${defs.join("\n")}\n]\n`,
        resolveDir: controllersDir,
        watchDirs: [controllersDir],
        loader: "js",
      }
    })
  },
}

// Each build's part of the manifest, merged into dist/manifest.json after any
// build ends without errors.
const manifestParts = {}

function manifestPlugin(part) {
  return {
    name: "manifest",
    setup(build) {
      build.onEnd((result) => {
        if (result.errors.length > 0) return

        const entries = {}

        for (const [out, meta] of Object.entries(result.metafile.outputs)) {
          const rel = path.relative(outdir, out).split(path.sep).join("/")

          if (meta.entryPoint && entryKeys[meta.entryPoint]) {
            entries[entryKeys[meta.entryPoint]] = rel
          } else if (rel.startsWith("fonts/")) {
            entries[`fonts/${path.basename(Object.keys(meta.inputs)[0])}`] = rel
          }
        }

        manifestParts[part] = entries
        writeManifest()
      })
    },
  }
}

const builds = {
  // every page's script, with its lazy chunks, and stylesheet
  main: ["client/js/index.js", "client/scss/index.scss"],
  // single files: no chunks to load
  capture: ["client/js/capture.js"],
  sw: ["client/js/notes/sw.js"],
}

function options(part, entryPoints) {
  const main = part === "main"

  return {
    entryPoints: entryPoints.map((p) => ({ in: p, out: out(p) })),
    outdir,
    bundle: true,
    format: main ? "esm" : "iife",
    splitting: main,
    minify: production,
    sourcemap: production ? "linked" : "inline",
    entryNames: production ? "[dir]/[name].[hash]" : "[dir]/[name]",
    chunkNames: "js/[name].[hash]",
    assetNames: "fonts/[name].[hash]",
    loader: { ".woff2": "file", ".woff": "file" },
    metafile: true,
    logLevel: "warning",
    plugins: [sassPlugin, controllersPlugin, manifestPlugin(part)],
  }
}

// out names an entry's output file, before the hash and extension.
function out(entry) {
  switch (entryKeys[entry]) {
    case "main.js":
      return "js/app"
    case "main.css":
      return "css/style"
    default:
      return `js/${entryKeys[entry].replace(/\.js$/, "")}`
  }
}

// copyStatic copies client/static/* to dist/static/<name>.<hash><ext>.
function copyStatic() {
  const entries = {}
  const dir = "client/static"
  fs.mkdirSync(path.join(outdir, "static"), { recursive: true })

  for (const name of fs.readdirSync(dir)) {
    const data = fs.readFileSync(path.join(dir, name))
    const hash = crypto.createHash("sha256").update(data).digest("hex").slice(0, 16)
    const ext = path.extname(name)
    const rel = `static/${path.basename(name, ext)}.${hash}${ext}`
    fs.writeFileSync(path.join(outdir, rel), data)
    entries[`static/${name}`] = rel
  }

  return entries
}

function writeManifest() {
  if (Object.keys(manifestParts).length < Object.keys(builds).length + 1) return

  const manifest = Object.assign({}, ...Object.values(manifestParts))
  fs.writeFileSync(path.join(outdir, "manifest.json"), JSON.stringify(manifest, null, 2) + "\n")

  if (process.env.PCOM_READY_FILE) {
    fs.writeFileSync(process.env.PCOM_READY_FILE, "")
  }
}

fs.rmSync(outdir, { recursive: true, force: true })
manifestParts.static = copyStatic()

if (watch) {
  for (const [part, entryPoints] of Object.entries(builds)) {
    const ctx = await esbuild.context(options(part, entryPoints))
    await ctx.watch()
  }
  console.log("watching client/ for changes")
} else {
  const results = await Promise.allSettled(
    Object.entries(builds).map(([part, entryPoints]) => esbuild.build(options(part, entryPoints))),
  )

  if (results.some((r) => r.status === "rejected")) process.exit(1)
}
