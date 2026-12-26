import { build } from 'esbuild';
import { readFile, copyFile, cp, readdir } from 'node:fs/promises';
import { resolve, sep } from 'node:path';

const src = resolve('../src');
await copyFile('../public/favicon.ico', '../static/favicon.ico');
const images = '../public/images';
await cp(images, '../static/images', { recursive: true });
const icons = (await readdir(images, { recursive: true }))
  .filter((name) => name.endsWith('.png'))
  .map((name) => name.split(sep).join('/'));
const options = {
  bundle: true,
  minify: true,
  target: 'es2021',
  nodePaths: [resolve('node_modules')],
  tsconfigRaw: { compilerOptions: { jsx: 'react-jsx' } },
};
await build({
  ...options,
  // Zen re-exports the entire Lucide namespace, preventing tree shaking.
  plugins: [{
    name: 'zen-icons',
    setup(build) {
      build.onResolve({ filter: /^lucide-react$/ }, ({ importer }) => {
        if (importer.split(sep).join('/').endsWith('/@umami/react-zen/dist/index.mjs')) {
          return { path: resolve('zen-icons.js') };
        }
      });
    },
  }],
  entryPoints: ['app.jsx'],
  outfile: '../static/app.js',
  // Source components outside this workspace must share the same React instance.
  alias: {
    '@': src,
    react: resolve('node_modules/react'),
    'react-dom': resolve('node_modules/react-dom'),
  },
  define: {
    ICON_PATHS: JSON.stringify(icons),
    'process.env.currentVersion': '"lite"',
    'process.env.NODE_ENV': '"production"',
  },
});
const tracker = await readFile(resolve(src, 'tracker/index.ts'), 'utf8');
await build({
  ...options,
  stdin: {
    contents: tracker
      .replaceAll('__COLLECT_API_HOST__', '')
      .replaceAll('__COLLECT_API_ENDPOINT__', '/api/send'),
    loader: 'ts',
    resolveDir: resolve(src, 'tracker'),
  },
  outfile: '../static/script.js',
});
