import { Navigate, Routes, Route, useLocation } from 'react-router'
import Layout from '@/components/Layout'
import { useReadingLocation } from '@/hooks/useReadingMotion'
import HomePage from '@/pages/HomePage'
import BlogPage from '@/pages/BlogPage'
import EssayPage from '@/pages/EssayPage'
import MomentsPage from '@/pages/MomentsPage'
import ArchivePage from '@/pages/ArchivePage'
import PostDetailPage, { PostPreviewPage } from '@/pages/PostDetailPage'
import PostEditorPage from '@/pages/PostEditorPage'
import NotFoundPage from '@/pages/NotFoundPage'
import LoginPage from '@/pages/LoginPage'
import TopicsPage from '@/pages/TopicsPage'
import LabPage from '@/pages/LabPage'
import FriendsPage from '@/pages/FriendsPage'
import AboutPage from '@/pages/AboutPage'
import ProtectedRoute from '@/components/ProtectedRoute'
import MarkdownImportPage from '@/pages/MarkdownImportPage'
import NotionSyncPage from '@/pages/NotionSyncPage'
import MediaLibraryPage from '@/pages/MediaLibraryPage'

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
  const location = useReadingLocation()
  return (
    <Routes location={location}>
      <Route element={<Layout />}>
        <Route path="/" element={<HomeRoute />} />
        <Route path="/topics" element={<TopicsPage />} />
        <Route path="/blog" element={<BlogPage />} />
        <Route path="/essays" element={<ProtectedRoute><EssayPage /></ProtectedRoute>} />
        <Route path="/moments/:id?" element={<MomentsPage />} />
        <Route path="/lab" element={<LabPage />} />
        <Route path="/friends" element={<FriendsPage />} />
        <Route path="/about" element={<AboutPage />} />
        <Route path="/archive" element={<ArchivePage />} />
        <Route path="/posts/:slug" element={<PostDetailPage />} />
        <Route path="/login" element={<LoginPage />} />
        <Route path="/editor/:slug?" element={<ProtectedRoute><PostEditorPage /></ProtectedRoute>} />
        <Route path="/preview" element={<ProtectedRoute><PostPreviewPage /></ProtectedRoute>} />
        <Route path="/admin/import" element={<ProtectedRoute><MarkdownImportPage /></ProtectedRoute>} />
        <Route path="/admin/notion" element={<ProtectedRoute><NotionSyncPage /></ProtectedRoute>} />
        <Route path="/admin/media" element={<ProtectedRoute><MediaLibraryPage /></ProtectedRoute>} />
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  )
}
