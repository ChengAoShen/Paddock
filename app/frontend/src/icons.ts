// The app's icons: Material Symbols Rounded (@material-symbols/svg-400 and
// svg-300, Apache-2.0), by meaning. Pages name icons by what they mean;
// this map picks the symbol. Weight 400 is the default (18/20px); weight
// 300 goes next to small text; the filled variant marks the selected state
// (the current sidebar item, phone tab, a toggle that is on).
// scripts/gen-icons.mjs reads this map and writes icons.gen.ts (only the
// symbols used) and the shell's copy (shellicons/glyphs_gen.go), so the
// native and the web icons are the same.

export const iconMap: Record<string, string> = {
  // Places
  board: "account_tree", "square.grid.2x2": "grid_view",
  bubble: "forum", "bubble.left.and.bubble.right": "forum",
  chart: "speed", gauge: "speed", "gauge.with.dots.needle.50percent": "speed", "chart.bar.xaxis": "bar_chart",
  routes: "route", "arrow.triangle.branch": "fork_right",
  picture: "photo_library", "photo.on.rectangle": "photo_library",
  cpu: "memory", "laptopcomputer.and.iphone": "devices", device: "desktop_windows",
  "books.vertical": "local_library", library: "local_library",
  gear: "settings", gearshape: "settings", settings: "settings",
  "person.crop.circle": "account_circle", people: "group",
  terminal: "terminal",
  // Actions
  "magnifyingglass": "search", search: "search",
  plus: "add", new: "add", minus: "remove", xmark: "close", check: "check", trash: "delete",
  fork: "call_split", approve: "verified_user", "checkmark.shield": "verified_user",
  "arrow.uturn.backward": "undo", restore: "history",
  "arrow.down.circle": "download_for_offline", "arrow.up": "arrow_upward", "arrow.right": "arrow_forward",
  paperclip: "attach_file", link: "link", qrcode: "qr_code", stop: "stop", play: "play_arrow", pause: "pause",
  wrench: "build", lock: "lock", bell: "notifications", moon: "dark_mode", globe: "language", eye: "visibility",
  more: "more_horiz", pin: "keep", open: "open_in_new", download: "download", filter: "filter_list",
  // Navigation
  "chevron.left": "chevron_left", "chevron.right": "chevron_right", "chevron.down": "keyboard_arrow_down", "chevron.up": "keyboard_arrow_up",
  back: "chevron_left", forward: "chevron_right",
  "line.3.horizontal": "menu", menu: "menu", "list.bullet": "format_list_bulleted",
  "sidebar.left": "left_panel_open", "sidebar.right": "right_panel_open",
  "rectangle.split.3x1": "view_column", "circle.hexagongrid": "hub", circle: "circle",
  // Workflows
  "arrow.triangle.2.circlepath": "sync", loop: "sync",
  clock: "schedule", schedule: "schedule", bolt: "bolt", trigger: "bolt", watch: "visibility",
  // Content
  brain: "psychology", doc: "description", image: "image", code: "code", folder: "folder", sparkle: "stars_2",
  // Conversations and Split (treeops.tsx, split.tsx)
  split: "arrow_split", cut: "content_cut", export: "ios_share", archive: "archive", unarchive: "unarchive",
  attach: "subdirectory_arrow_right", move: "drive_file_move", rename: "edit", rejoin: "call_merge", drag: "drag_indicator",
  result: "task_alt", suggest: "lightbulb", quote: "format_quote", expand: "unfold_more", collapse: "unfold_less", import: "download",
};
