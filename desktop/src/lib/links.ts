// Product web links the desktop opens in the browser. Centralized so the "Upgrade"
// destination can be repointed in one place. Points at the dashboard's billing
// page, where plans are bought and managed. It goes through /login because that
// keeps the destination for signed-out users; signed-in users skip straight on.
export const UPGRADE_URL = "https://app.trqsh.uz/login?next=%2Fbilling";

/** Telegram, for payment questions and other support. */
export const SUPPORT_URL = "https://t.me/hamroqulovv";
