import "@testing-library/jest-dom/vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { TrackVersions } from "./TrackVersions";
import type { Track } from "../types";

it("shows Unknown honestly and selects an alternative with its own source and ISRC", () => {
  const play = vi.fn();
  const t: Track = {
    id: "vk:one",
    title: "Song",
    artist: "Artist",
    source: "vk",
    duration: 180,
    accent: "violet",
    versionInfo: { kind: "unknown", contentRating: "unknown", confidence: 0 },
    discoverySources: ["deezer"],
    alternatives: [
      {
        id: "original",
        service: "soundcloud",
        title: "Song (Original Version)",
        artists: ["Artist"],
        isrc: "USAAA2600001",
        versionInfo: { kind: "original", contentRating: "explicit", confidence: 0.8 },
        availability: "unchecked",
      },
    ],
  };
  render(<TrackVersions track={t} onPlay={play} />);
  expect(screen.getByText(/unknown · unknown/)).toBeInTheDocument();
  expect(screen.getByText(/Найдено: deezer/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { hidden: true }));
  expect(play).toHaveBeenCalledWith(
    expect.objectContaining({
      id: "soundcloud:original",
      source: "soundcloud",
      forcedSource: true,
      isrc: "USAAA2600001",
      versionInfo: expect.objectContaining({ kind: "original" }),
    }),
  );
});
