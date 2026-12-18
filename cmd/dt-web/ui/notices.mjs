// Vite includes JS dependencies automatically. Add the vendored UI and CSS/font notices.
import { appendFileSync, readFileSync } from 'node:fs'

for (const [name, file] of [
  ['Adapted components and sounds', '../../../UI-NOTICES.md'],
  ['Geist', 'node_modules/@fontsource-variable/geist/LICENSE'],
  ['tw-animate-css', 'node_modules/tw-animate-css/LICENSE'],
  ['Tailwind CSS', 'node_modules/tailwindcss/LICENSE'],
]) {
  appendFileSync('../static/app/assets/third-party-notices.txt',
    '\n\n## ' + name + '\n\n' + readFileSync(file, 'utf8'))
}
