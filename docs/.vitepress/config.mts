import { defineConfig } from "vitepress";

const repo = "https://github.com/bnidev/trac2gitlab";

export default defineConfig({
  title: "trac2gitlab",
  description: "Migrate Trac tickets, comments, attachments and wiki pages to GitLab, with their original dates and authors.",
  base: "/trac2gitlab/",
  cleanUrls: true,
  lastUpdated: true,
  head: [["link", { rel: "icon", type: "image/svg+xml", href: "/trac2gitlab/logo.svg" }]],
  // Dark code boxes in both modes, like the wizard.
  markdown: { theme: { light: "github-dark", dark: "github-dark" } },
  themeConfig: {
    logo: { light: "/logo.svg", dark: "/logo-dark.svg", alt: "" },
    nav: [
      { text: "Guide", link: "/getting-started" },
      { text: "CLI", link: "/cli" },
      { text: "Download", link: `${repo}/releases/latest` },
      { text: "Changelog", link: `${repo}/blob/main/CHANGELOG.md` },
    ],
    sidebar: [
      {
        text: "Guide",
        items: [
          { text: "Getting started", link: "/getting-started" },
          { text: "Migration flow", link: "/migration-flow" },
          { text: "Configuration", link: "/configuration" },
          { text: "Limitations", link: "/limitations" },
        ],
      },
      {
        text: "Reference",
        items: [{ text: "CLI", link: "/cli" }],
      },
      {
        text: "Contributing",
        items: [{ text: "Development", link: "/development" }],
      },
    ],
    search: { provider: "local" },
    socialLinks: [{ icon: "github", link: repo }],
    editLink: {
      pattern: `${repo}/edit/main/docs/:path`,
      text: "Edit this page on GitHub",
    },
    footer: { message: "Released under the MIT License." },
  },
});
