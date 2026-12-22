import { useEffect, useState } from 'react'
import Sidebar from '../../components/sidebar/Sidebar'
import { api } from '../../apiClient'
import styles from './home-page.module.css'

export default function HomePage() {
  // an example call behind the session: GET /api/me
  const [username, setUsername] = useState('')
  useEffect(() => {
    let cancelled = false
    api.getMe()
      .then((response) => {
        if (!cancelled) setUsername(response.data.username)
      })
      .catch(() => {
        // a 401 is handled by apiClient (back to /login)
      })
    return () => {
      cancelled = true
    }
  }, [])

  return (
    <div className={styles.layout}>
      <Sidebar />

      <main className={styles.content}>
        <header className={styles.header}>
          <h2>Home</h2>
          <p>A clean framework canvas ready for your features.</p>
          {username && <p>Signed in as {username}</p>}
        </header>

        <section className={styles.cardGrid}>
          <article className={styles.card}>
            <h3>Widget Area</h3>
            <p>Place dashboard cards, tables, or charts here.</p>
          </article>
          <article className={styles.card}>
            <h3>Feature Area</h3>
            <p>Use this section as a starting point for module pages.</p>
          </article>
        </section>
      </main>
    </div>
  )
}
