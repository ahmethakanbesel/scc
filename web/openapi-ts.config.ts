import { defineConfig } from '@hey-api/openapi-ts'

// Types only: the app calls the API through src/api/client.ts.
export default defineConfig({
  input: '../contracts/api.yaml',
  output: 'src/api/gen',
  plugins: ['@hey-api/typescript'],
})
