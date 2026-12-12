import { useState } from 'react';
import { loginUser, registerUser } from '../lib/api';

const fieldStyle = {
  width: '100%',
  minHeight: 48,
  padding: '12px 16px',
  font: 'inherit',
  fontSize: 15,
  color: '#1c1a17',
  background: '#fff',
  border: '1px solid #d7cdbd',
  borderRadius: 12,
  outline: 'none',
};

const labelStyle = {
  display: 'block',
  fontSize: 13,
  fontWeight: 600,
  color: '#1c1a17',
  marginBottom: 8,
};

/**
 * Auth — split-screen sign in / register.
 * Calls registerUser then loginUser, then onSuccess().
 * Props: onSuccess
 */
export default function Auth({ onSuccess }) {
  const [mode, setMode] = useState('login');
  const [username, setUsername] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const isRegister = mode === 'register';

  const submit = async (event) => {
    event.preventDefault();
    const trimmedUser = username.trim();
    if (!trimmedUser || !password) {
      setError('Enter your username and password.');
      return;
    }
    if (isRegister && !email.trim()) {
      setError('Enter your email address.');
      return;
    }
    setBusy(true);
    setError('');
    try {
      if (isRegister) {
        await registerUser(trimmedUser, email.trim(), password);
      }
      await loginUser(trimmedUser, password);
      onSuccess?.();
    } catch (err) {
      setError(err?.message || (isRegister ? 'Could not create that account.' : 'Could not sign in.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'grid',
        gridTemplateColumns: 'minmax(0, 0.92fr) minmax(0, 1.08fr)',
        background: '#f7f4ef',
        color: '#1c1a17',
      }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: '48px 32px',
        }}
      >
        <div style={{ width: '100%', maxWidth: 420 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: 44 }}>
            <span
              style={{
                width: 40, height: 40, borderRadius: 12, background: '#1c1a17', color: '#fff',
                display: 'grid', placeItems: 'center', flex: '0 0 auto',
              }}
              aria-hidden="true"
            >
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round">
                <circle cx="12" cy="12" r="8.5" />
                <circle cx="12" cy="12" r="3" fill="#ff385c" stroke="none" />
              </svg>
            </span>
            <span>
              <span style={{ display: 'block', fontSize: 18, fontWeight: 700, letterSpacing: '-0.02em' }}>Photobooth</span>
              <span style={{ display: 'block', fontSize: 11.5, color: '#817a6d' }}>Your memory library</span>
            </span>
          </div>

          <h1 style={{ fontFamily: "'Fraunces', Georgia, serif", fontWeight: 420, fontSize: 40, letterSpacing: '-0.035em', marginBottom: 10 }}>
            {isRegister ? 'Make your library home.' : 'Welcome back.'}
          </h1>
          <p style={{ color: '#4b473f', fontSize: 15, lineHeight: 1.55, marginBottom: 28 }}>
            {isRegister
              ? 'A calmer way through your photos. We’ll find the people, places, and moments worth keeping.'
              : 'Pick up where you left off. Your moments are already waiting.'}
          </p>

          <form onSubmit={submit} noValidate>
            {isRegister ? (
              <div style={{ marginBottom: 16 }}>
                <label style={labelStyle} htmlFor="auth-username">Username</label>
                <input
                  id="auth-username"
                  style={fieldStyle}
                  type="text"
                  autoComplete="username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  placeholder="e.g. alex"
                  required
                />
              </div>
            ) : (
              <div style={{ marginBottom: 16 }}>
                <label style={labelStyle} htmlFor="auth-username">Username</label>
                <input
                  id="auth-username"
                  style={fieldStyle}
                  type="text"
                  autoComplete="username"
                  value={username}
                  onChange={(event) => setUsername(event.target.value)}
                  placeholder="Your username"
                  required
                />
              </div>
            )}

            {isRegister ? (
              <div style={{ marginBottom: 16 }}>
                <label style={labelStyle} htmlFor="auth-email">Email</label>
                <input
                  id="auth-email"
                  style={fieldStyle}
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(event) => setEmail(event.target.value)}
                  placeholder="you@example.com"
                  required
                />
              </div>
            ) : null}

            <div style={{ marginBottom: 20 }}>
              <label style={labelStyle} htmlFor="auth-password">Password</label>
              <input
                id="auth-password"
                style={fieldStyle}
                type="password"
                autoComplete={isRegister ? 'new-password' : 'current-password'}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                placeholder={isRegister ? 'At least 8 characters' : 'Your password'}
                required
              />
            </div>

            {error ? (
              <div
                role="alert"
                style={{
                  background: '#fdecea',
                  color: '#8a2110',
                  border: '1px solid #f2c2bb',
                  borderRadius: 12,
                  padding: '12px 14px',
                  fontSize: 13.5,
                  marginBottom: 16,
                }}
              >
                {error}
              </div>
            ) : null}

            <button
              type="submit"
              disabled={busy}
              style={{
                width: '100%',
                minHeight: 48,
                border: 0,
                borderRadius: 999,
                background: busy ? '#e58a9d' : '#ff385c',
                color: '#fff',
                font: 'inherit',
                fontSize: 15,
                fontWeight: 600,
                cursor: busy ? 'not-allowed' : 'pointer',
                boxShadow: '0 10px 24px rgba(255,56,92,.24)',
              }}
            >
              {busy ? (isRegister ? 'Creating account…' : 'Signing in…') : (isRegister ? 'Create account' : 'Sign in')}
            </button>
          </form>

          <p style={{ marginTop: 22, fontSize: 13.5, color: '#4b473f', textAlign: 'center' }}>
            {isRegister ? 'Already have an account?' : 'New to Photobooth?'}{' '}
            <button
              type="button"
              onClick={() => {
                setMode(isRegister ? 'login' : 'register');
                setError('');
                setPassword('');
              }}
              style={{
                background: 'none',
                border: 0,
                padding: 0,
                color: '#e02b50',
                font: 'inherit',
                fontWeight: 600,
                cursor: 'pointer',
              }}
            >
              {isRegister ? 'Sign in' : 'Create an account'}
            </button>
          </p>

          <p style={{ marginTop: 32, fontSize: 11.5, color: '#817a6d', lineHeight: 1.5 }}>
            By continuing you agree to keep this library private to your account.
          </p>
        </div>
      </div>

      <div
        style={{
          position: 'relative',
          overflow: 'hidden',
          background: '#191713',
          color: '#f4f0e8',
          minHeight: 420,
        }}
        aria-hidden="true"
      >
        <div
          style={{
            position: 'absolute',
            inset: 0,
            background:
              'radial-gradient(90% 70% at 20% 10%, rgba(255,56,92,.34), transparent 60%), radial-gradient(80% 80% at 90% 20%, rgba(232,203,174,.28), transparent 60%), radial-gradient(70% 90% at 50% 100%, rgba(31,122,82,.25), transparent 65%), linear-gradient(150deg, #24211c, #121110 60%)',
          }}
        />

        <div
          style={{
            position: 'absolute',
            left: '8%',
            top: '12%',
            width: '34%',
            aspectRatio: '0.82',
            borderRadius: 18,
            background: 'linear-gradient(155deg, #f0c9a8, #d98e72 55%, #8f4b4a)',
            boxShadow: '0 30px 60px rgba(0,0,0,.45)',
            transform: 'rotate(-7deg)',
            border: '5px solid rgba(255,255,255,.92)',
          }}
        >
          <div
            style={{
              position: 'absolute',
              left: '12%',
              right: '12%',
              bottom: '16%',
              fontFamily: "'Fraunces', Georgia, serif",
              fontSize: 20,
              lineHeight: 1.1,
              color: '#fff8ef',
            }}
          >
            Slow mornings,
            <br />
            kept close.
          </div>
        </div>

        <div
          style={{
            position: 'absolute',
            right: '10%',
            top: '16%',
            width: '30%',
            aspectRatio: '1',
            borderRadius: 16,
            background: 'linear-gradient(150deg, #a9c6b8, #5d8579 60%, #2f4a44)',
            boxShadow: '0 30px 60px rgba(0,0,0,.45)',
            transform: 'rotate(5deg)',
            border: '5px solid rgba(255,255,255,.92)',
          }}
        >
          <div
            style={{
              position: 'absolute',
              left: '12%',
              right: '12%',
              bottom: '14%',
              fontSize: 11,
              fontWeight: 600,
              letterSpacing: '.08em',
              textTransform: 'uppercase',
              color: 'rgba(255,255,255,.9)',
            }}
          >
            People, places, light
          </div>
        </div>

        <div
          style={{
            position: 'absolute',
            left: '24%',
            bottom: '13%',
            width: '40%',
            aspectRatio: '1.35',
            borderRadius: 16,
            background: 'linear-gradient(155deg, #f4e6cf, #d9b48a 55%, #a9714f)',
            boxShadow: '0 30px 60px rgba(0,0,0,.45)',
            transform: 'rotate(3deg)',
            border: '5px solid rgba(255,255,255,.92)',
          }}
        >
          <div
            style={{
              position: 'absolute',
              top: '12%',
              left: '12%',
              right: '12%',
              height: '28%',
              borderRadius: 8,
              background: 'rgba(255,255,255,.32)',
            }}
          />
          <div
            style={{
              position: 'absolute',
              left: '12%',
              right: '24%',
              bottom: '16%',
              fontFamily: "'Fraunces', Georgia, serif",
              fontSize: 17,
              color: '#fff8ef',
            }}
          >
            Auto-tagged,
            <br />
            never lost.
          </div>
        </div>

        <div
          style={{
            position: 'absolute',
            left: '6%',
            bottom: '8%',
            display: 'inline-flex',
            alignItems: 'center',
            gap: 8,
            background: 'rgba(255,255,255,.12)',
            border: '1px solid rgba(255,255,255,.22)',
            backdropFilter: 'blur(10px)',
            borderRadius: 999,
            padding: '9px 14px',
            fontSize: 12,
            fontWeight: 600,
          }}
        >
          <span style={{ width: 7, height: 7, borderRadius: '50%', background: '#7be0a6' }} />
          AI finds the people for you
        </div>

        <div
          style={{
            position: 'absolute',
            right: '7%',
            bottom: '9%',
            display: 'flex',
            gap: 6,
            opacity: 0.85,
          }}
          aria-hidden="true"
        >
          {['#ff385c', '#f0c9a8', '#7be0a6', '#a9c6b8'].map((color) => (
            <span key={color} style={{ width: 10, height: 10, borderRadius: '50%', background: color }} />
          ))}
        </div>
      </div>
    </div>
  );
}