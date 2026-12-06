import fs from 'node:fs'
import path from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

function nexusAssetsDevPlugin(): Plugin {
  const assetsDir = path.resolve(import.meta.dirname, '..', 'assets')
  return {
    name: 'nexus-assets-dev',
    configureServer(server) {
      server.middlewares.use('/nexus-assets', (req, res, next) => {
        const cleanUrl = (req.url || '/').split('?')[0].replace(/^\/+/, '')
        const target = path.resolve(assetsDir, cleanUrl)
        if (!target.startsWith(assetsDir) || !fs.existsSync(target) || fs.statSync(target).isDirectory()) {
          next()
          return
        }
        const ext = path.extname(target).toLowerCase()
        const mime =
          ext === '.png'
            ? 'image/png'
            : ext === '.jpg' || ext === '.jpeg'
              ? 'image/jpeg'
              : ext === '.svg'
                ? 'image/svg+xml'
                : ext === '.ico'
                  ? 'image/x-icon'
                  : 'application/octet-stream'
        res.setHeader('Content-Type', mime)
        fs.createReadStream(target).pipe(res)
      })
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), nexusAssetsDevPlugin()],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, 'src'),
    },
  },
  server: {
    host: '127.0.0.1',
    port: 5179,
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
