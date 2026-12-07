/** Leaving the app for another site (an SSO provider). Tests replace go. */
export const browser = {
  go(url: string) {
    window.location.assign(url)
  },
}
