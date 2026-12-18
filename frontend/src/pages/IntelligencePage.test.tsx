import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";
import IntelligencePage from "./IntelligencePage";

const api=vi.hoisted(()=>({get:vi.fn(),update:vi.fn()}));
vi.mock("../shared/api/intelligence",()=>({getIntelligenceFlow:api.get,updateIntelligenceFlow:api.update}));
vi.mock("../shared/api/client",async (original)=>({...(await original<typeof import("../shared/api/client")>()),listFavorites:async()=>[],listPlaylists:async()=>[],createPlaylist:vi.fn(),addTrackToPlaylist:vi.fn()}));
vi.mock("../shared/lib/useRecoFeedback",()=>({useRecoFeedback:()=>({scoreFor:()=>0,rate:vi.fn(),saving:false})}));
beforeEach(()=>{api.get.mockResolvedValue({sessionId:"",tracks:[]});api.update.mockResolvedValue({sessionId:"new",tracks:[],flow:{issued:[],excluded:[],excludedArtists:[]}});});
function mount(){render(<MemoryRouter><QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><IntelligencePage/></QueryClientProvider></MemoryRouter>);}
it("sends the selected mode and context, and displays a truthful empty response",async()=>{
  mount();await waitFor(()=>expect((screen.getByRole("button",{name:"Начать новую сессию"}) as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(screen.getByRole("button",{name:/Эксперимент/}));
  fireEvent.click(screen.getByRole("button",{name:"Начать новую сессию"}));
  await waitFor(()=>expect(api.update).toHaveBeenCalledWith(expect.objectContaining({action:"new",mode:"experiment",kind:"surprise"})));
  expect(await screen.findByText(/Доступных новых записей недостаточно/)).toBeTruthy();
});
it("shows API errors without inventing tracks",async()=>{
  api.update.mockRejectedValue(new Error("Источник временно недоступен"));mount();
  await waitFor(()=>expect((screen.getByRole("button",{name:"Начать новую сессию"}) as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(screen.getByRole("button",{name:"Начать новую сессию"}));
  expect((await screen.findByRole("alert")).textContent || "").toContain("Источник временно недоступен");
});
