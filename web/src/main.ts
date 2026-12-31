import { mount } from 'svelte';
import App from './App.svelte';
import './app.css';

const target = document.getElementById('app');
if (!target) {
  throw new Error('Agenrail UI failed to find #app mount point');
}

mount(App, { target });
