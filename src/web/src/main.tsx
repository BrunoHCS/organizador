import React from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './pages/App';
import './styles.css';
import './video-courses.css';
import './tailwind.css';

createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
