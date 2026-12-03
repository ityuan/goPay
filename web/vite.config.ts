import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig({plugins:[vue()],build:{rollupOptions:{input:{main:'index.html',admin:'admin/index.html',merchant:'merchant/index.html',cashier:'cashier/index.html'}}},server:{host:'127.0.0.1',proxy:{'/admin/v1':{target:'http://127.0.0.1:8080',changeOrigin:false},'/cashier/v1':{target:'http://127.0.0.1:8081',changeOrigin:false},'/portal/v1':{target:'http://127.0.0.1:8081',changeOrigin:false},'/open/v1':{target:'http://127.0.0.1:8081',changeOrigin:false}}}})
