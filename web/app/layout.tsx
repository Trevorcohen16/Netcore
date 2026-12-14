import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Netcore — Network Operations",
  description: "Network operations and infrastructure intelligence for ISPs, WISPs, MSPs, and IT teams.",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <html lang="en"><body>{children}</body></html>;
}
