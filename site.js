const demo = document.querySelector('#demo');
const demoLink = document.querySelector('#show-demo');
const video = demo.querySelector('video');

function isPlainClick(event) {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

demoLink.addEventListener('click', event => {
  if (!isPlainClick(event) || typeof demo.showModal !== 'function') return;
  event.preventDefault();
  demo.showModal();
  video.play().catch(() => {
    // The native controls remain available when playback is blocked.
  });
});

demo.addEventListener('close', () => {
  video.pause();
});

const install = document.querySelector('#install');
const tablist = install.querySelector('[role="tablist"]');
const tabs = [...tablist.querySelectorAll('[role="tab"]')];

function selectPlatform(selectedTab) {
  for (const tab of tabs) {
    const active = tab === selectedTab;
    const panel = document.getElementById(tab.getAttribute('aria-controls'));
    tab.setAttribute('aria-selected', active);
    tab.tabIndex = active ? 0 : -1;
    panel.hidden = !active;
  }
}

function tabFromHash() {
  return tabs.find(tab => location.hash === '#' + tab.getAttribute('aria-controls'));
}

for (const tab of tabs) {
  const panel = document.getElementById(tab.getAttribute('aria-controls'));
  panel.setAttribute('role', 'tabpanel');
  panel.tabIndex = 0;
  panel.setAttribute('aria-labelledby', tab.id);
  tab.addEventListener('click', () => {
    selectPlatform(tab);
    history.replaceState(null, '', '#' + panel.id);
  });
}

tablist.addEventListener('keydown', event => {
  const index = tabs.indexOf(event.target);
  if (index < 0) return;

  let destination;
  switch (event.key) {
    case 'ArrowRight': destination = (index + 1) % tabs.length; break;
    case 'ArrowLeft': destination = (index - 1 + tabs.length) % tabs.length; break;
    case 'Home': destination = 0; break;
    case 'End': destination = tabs.length - 1; break;
    default: return;
  }
  event.preventDefault();
  tabs[destination].focus();
  tabs[destination].click();
});

function openLinkedPlatform() {
  const tab = tabFromHash();
  if (tab) {
    selectPlatform(tab);
    install.scrollIntoView();
  }
}

for (const link of document.querySelectorAll('.actions a')) {
  link.addEventListener('click', event => {
    if (!isPlainClick(event)) return;
    const tab = tabs.find(item => '#' + item.getAttribute('aria-controls') === link.hash);
    if (!tab) return;

    event.preventDefault();
    if (location.hash !== link.hash) history.pushState(null, '', link.hash);
    openLinkedPlatform();
    tab.focus({ preventScroll: true });
  });
}

tablist.hidden = false;
selectPlatform(tabFromHash() ?? tabs[0]);
if (tabFromHash()) window.addEventListener('load', openLinkedPlatform, { once: true });
window.addEventListener('hashchange', openLinkedPlatform);
