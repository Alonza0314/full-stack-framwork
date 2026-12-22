import LoginPage from './page/login/LoginPage'
import { Navigate, Route, Routes } from 'react-router-dom'
import HomePage from './page/home/HomePage'
import { hasSession } from './auth/session'

// RequireAuth only hides pages from a browser that is plainly signed out;
// the backend checks the session on every API call (a 401 sends the user
// back to /login, see apiClient.ts).
function RequireAuth({ children }: { children: React.ReactNode }) {
  if (!hasSession()) {
    return <Navigate to="/login" replace />
  }

  return <>{children}</>
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route
        path="/"
        element={(
          <RequireAuth>
            <HomePage />
          </RequireAuth>
        )}
      />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
