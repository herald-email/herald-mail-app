import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

import cloudflare from '@astrojs/cloudflare';

export default defineConfig({
  site: 'https://docs.herald-mail.app',

  integrations: [
    starlight({
      title: 'Herald Docs',
      description: 'User and integration documentation for Herald, the GUI-like terminal mail and calendar workspace.',
      favicon: '/favicon.ico',
      customCss: ['/src/styles/theme-gallery.css'],
      head: [
        {
          tag: 'link',
          attrs: {
            rel: 'icon',
            type: 'image/png',
            sizes: '16x16',
            href: '/favicon-16x16.png',
          },
        },
        {
          tag: 'link',
          attrs: {
            rel: 'icon',
            type: 'image/png',
            sizes: '32x32',
            href: '/favicon-32x32.png',
          },
        },
        {
          tag: 'link',
          attrs: {
            rel: 'apple-touch-icon',
            sizes: '180x180',
            href: '/apple-touch-icon.png',
          },
        },
        {
          tag: 'script',
          attrs: {
            src: '/scripts/theme-gallery.js',
            defer: true,
          },
        },
      ],
      social: [
        {
          icon: 'github',
          label: 'GitHub',
          href: 'https://github.com/herald-email/herald-mail-app',
        },
      ],
      sidebar: [
        {
          label: 'Getting Started',
          items: [
            { label: 'Overview', slug: '' },
            { label: "What's New", slug: 'whats-new-in-v0-17' },
            { label: 'Install and run', slug: 'getting-started' },
            { label: 'First 5 Minutes', slug: 'first-5-minutes' },
            { label: 'Nightly Builds', slug: 'nightly-builds' },
            { label: 'First-run wizard', slug: 'first-run-wizard' },
            { label: 'Run without email', slug: 'demo-mode' },
            { label: 'Provider setup', slug: 'provider-setup' },
            { label: 'Gmail', slug: 'gmail-setup' },
            { label: 'Custom IMAP', slug: 'custom-imap' },
          ],
        },
        {
          label: 'Using Herald',
          items: [
            { label: 'Global UI', slug: 'using-herald/global-ui' },
            { label: 'Timeline', slug: 'using-herald/timeline' },
            { label: 'Compose', slug: 'using-herald/compose' },
            { label: 'Calendar', slug: 'using-herald/calendar' },
            { label: 'Cleanup', slug: 'using-herald/cleanup' },
            { label: 'Contacts', slug: 'using-herald/contacts' },
          ],
        },
        {
          label: 'Feature Guides',
          items: [
            { label: 'Search', slug: 'features/search' },
            { label: 'AI Features', slug: 'features/ai' },
            { label: 'Chat Panel', slug: 'features/chat' },
            { label: 'Herald Memories', slug: 'features/memories' },
            { label: 'Rules and Automation', slug: 'features/rules-automation' },
            { label: 'Attachments', slug: 'features/attachments' },
            { label: 'Text Selection', slug: 'features/text-selection' },
            { label: 'Settings', slug: 'features/settings' },
            { label: 'Themes', slug: 'themes' },
            { label: 'Sync and Status', slug: 'features/sync-status' },
            { label: 'Destructive Actions', slug: 'features/destructive-actions' },
            { label: 'Notifications and Deep Links', slug: 'features/notifications' },
          ],
        },
        {
          label: 'Advanced',
          items: [
            { label: 'MCP Server', slug: 'advanced/mcp' },
            { label: 'SSH Mode', slug: 'advanced/ssh-mode' },
            { label: 'Daemon Commands', slug: 'advanced/daemon' },
            { label: 'Demo GIF Workflow', slug: 'advanced/demo-gifs' },
            { label: 'Privacy and Security', slug: 'security-privacy' },
            { label: 'Disconnect an Account', slug: 'advanced/account-disconnect' },
          ],
        },
        {
          label: 'Reference',
          items: [
            { label: 'All Keybindings', slug: 'reference/keybindings' },
            { label: 'Config Reference', slug: 'reference/config' },
            { label: 'FAQ', slug: 'faq' },
            { label: 'Troubleshooting', slug: 'troubleshooting' },
            { label: 'Uninstall', slug: 'uninstall' },
          ],
        },
        {
          label: 'Development',
          items: [
            { label: 'Local OAuth Builds', slug: 'development/local-oauth-builds' },
            { label: 'Regenerate Screenshots', slug: 'development/regenerate-screenshots' },
          ],
        },
        {
          label: 'Release Archive',
          items: [
            { label: "What's New in v0.17", slug: 'whats-new-in-v0-17' },
            { label: "What's New in v0.16", slug: 'whats-new-in-v0-16' },
            { label: "What's New in v0.15", slug: 'whats-new-in-v0-15' },
            { label: "What's New in v0.14", slug: 'whats-new-in-v0-14' },
            { label: "What's New in v0.13", slug: 'whats-new-in-v0-13' },
            { label: "What's New in v0.12", slug: 'whats-new-in-v0-12' },
            { label: "What's New in v0.11", slug: 'whats-new-in-v0-11' },
            { label: "What's New in v0.10", slug: 'whats-new-in-v0-10' },
            { label: "What's New in v0.9", slug: 'whats-new-in-v0-9' },
            { label: "What's New in v0.8", slug: 'whats-new-in-v0-8' },
            { label: "What's New in v0.7", slug: 'whats-new-in-v0-7' },
            { label: "What's New in v0.6", slug: 'whats-new-in-v0-6' },
            { label: "What's New in v0.5", slug: 'whats-new-in-v0-5' },
            { label: "What's New in v0.4", slug: 'whats-new-in-v0-4' },
            { label: "What's New in v0.1", slug: 'whats-new-in-v0-1' },
          ],
        },
      ],
    }),
  ],

  adapter: cloudflare({
    imageService: 'compile',
  }),
});
