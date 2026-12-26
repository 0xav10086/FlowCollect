import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { buildApiUrl } from '@/utils/http'

// 定义路由元信息类型
declare module 'vue-router' {
    interface RouteMeta {
        requiresAuth?: boolean
        roles?: string[]
    }
}

const routes: Array<RouteRecordRaw> = [
    {
        path: '/',
        name: 'Login',
        component: () => import('../views/Login.vue'),
        meta: { requiresAuth: false }
    },
    {
        path: '/home',
        name: 'Home',
        component: () => import('../views/HomeView.vue'),
        meta: { requiresAuth: true }
    },
    {
        path: '/:pathMatch(.*)*',
        name: 'NotFound',
        component: () => import('../views/404.vue'),
        meta: {
            title: '404 Not Found'
        }
    }
]

const router = createRouter({
    history: createWebHistory(),
    routes
})

// 路由守卫
router.beforeEach(async (to, from) => {
    const token = localStorage.getItem('token')

    // 检查路由是否需要认证
    if (to.meta.requiresAuth) {
        if (!token) {
            // 未登录，重定向到登录页
            return { name: 'Login', query: { redirect: to.fullPath } }
        }

        try {
            // 验证token有效性（可选）
            const isValid = await verifyToken(token)
            if (!isValid) {
                localStorage.removeItem('token')
                return { name: 'Login' }
            }
        } catch {
            return { name: 'Login' }
        }
    }

    // 如果已经登录但访问登录页，重定向到首页
    if (to.name === 'Login' && token) {
        return { name: 'Home' }
    }
})

const TOKEN_VERIFY_TTL_MS = 60_000
let verifiedToken = ''
let verifiedAt = 0

// 通过受保护接口校验 Token 有效性（内存短缓存 60s，避免切换路由高频请求）
async function verifyToken(token: string): Promise<boolean> {
    if (!token) {
        verifiedToken = ''
        verifiedAt = 0
        return false
    }
    if (token === verifiedToken && Date.now() - verifiedAt < TOKEN_VERIFY_TTL_MS) {
        return true
    }
    try {
        const res = await fetch(buildApiUrl('/api/devices'), {
            headers: {
                Authorization: `Bearer ${token}`
            }
        })
        if (res.ok) {
            verifiedToken = token
            verifiedAt = Date.now()
            return true
        }
        verifiedToken = ''
        verifiedAt = 0
        return false
    } catch {
        verifiedToken = ''
        verifiedAt = 0
        return false
    }
}

export default router