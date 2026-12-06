import { Drawer } from './components/Drawer'
import { MapView } from './components/MapView'
import { useStream } from './hooks/useStream'
import { useStore } from './store'

const CONN_LABEL = { connecting: 'Connecting…', open: 'Live', reconnecting: 'Reconnecting…' } as const

export default function App() {
  useStream()
  const conn = useStore((s) => s.conn)
  const count = useStore((s) => s.ids.length)
  const hydrated = useStore((s) => s.hydrated)
  const selected = useStore((s) => s.selected)

  return (
    <div className="app">
      <header className="topbar">
        <h1>Telemetry Monitor</h1>
        <span className="pill">{count} device{count === 1 ? '' : 's'}</span>
        <span className={`conn ${conn}`} role="status">
          <i aria-hidden="true" />
          {CONN_LABEL[conn]}
        </span>
      </header>
      <main>
        <MapView />
        {hydrated && count === 0 && <p className="banner">No devices yet. Start the simulator to see markers.</p>}
        {!hydrated && conn === 'reconnecting' && <p className="banner err">Cannot reach the backend. Retrying…</p>}
        {selected && (
          <div className="drawer-slot">
            <Drawer key={selected} id={selected} />
          </div>
        )}
      </main>
    </div>
  )
}
