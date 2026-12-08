import { Navigate, Routes, Route, useLocation } from 'react-router'
import Layout from '@/components/Layout'
import HomePage from '@/pages/HomePage'
import BlogPage from '@/pages/BlogPage'
import EssayPage from '@/pages/EssayPage'
import MomentsPage from '@/pages/MomentsPage'
import ArchivePage from '@/pages/ArchivePage'
import PostDetailPage from '@/pages/PostDetailPage'
import PostEditorPage from '@/pages/PostEditorPage'
import NotFoundPage from '@/pages/NotFoundPage'
import LoginPage from '@/pages/LoginPage'
import TopicsPage from '@/pages/TopicsPage'
import ProtectedRoute from '@/components/ProtectedRoute'

function HomeRoute() {
  const location = useLocation()
  if (location.hash === '#topics') return <Navigate to={`/topics${location.search}`} replace />
  const params = new URLSearchParams(location.search)
  if (params.has('q') || params.has('tag') || params.has('page')) {
    return <Navigate to={`/blog${location.search}`} replace />
  }
  return <HomePage />
}

export default function App() {
  return (
    <Routes>
      <Route element={<Layout />}>
        <Route path="/" element={<HomeRoute />} />
        <Route path="/topics" element={<TopicsPage />} />
        <Route path="/blog" element={<BlogPage />} />
        <Route path="/essays" element={<ProtectedRoute><EssayPage /></ProtectedRoute>} />
        <Route path="/moments/:id?" element={<MomentsPage />} />
        <Route path="/archive" element={<ArchivePage />} />
        <Route path="/posts/:slug" element={<PostDetailPage />} />
        <Route path="/login" element={<LoginPage />} />
        <Route path="/editor" element={<ProtectedRoute><PostEditorPage /></ProtectedRoute>} />
        <Route path="/editor/:slug" element={<ProtectedRoute><PostEditorPage /></ProtectedRoute>} />
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  )
}
