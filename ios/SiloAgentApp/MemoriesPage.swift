import SiloClient
import SwiftUI

/// The Bot's memories, grouped by when they were saved and narrowed by chips (All, Preferences,
/// Lessons, Facts, Work, Noticed, Retired; All leaves the retired out), or ranked by meaning for a
/// search. The Bot writes them with `remember` and its memory keeper reads quiet chats; the human
/// reads and searches, and a manager deletes, keeps what the keeper only noticed and puts back what
/// was retired. The logic is `MemoryView`, the web's `memoryView.ts`.
struct MemoriesPage: View {
    @Environment(AppModel.self) private var model
    @State private var memories: [Silo_V1_Memory] = []
    @State private var filter: MemoryView.Filter = .all
    @State private var query = ""
    @State private var results: [Silo_V1_Memory]?
    @State private var searching = false
    @State private var searchFailed = false
    @State private var loaded = false
    @State private var kept = 0

    private var manager: Bool { model.selectedBot?.role == "manage" }
    private var searchMode: Bool { !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    private var chips: [MemoryView.Filter] { MemoryView.chips(memories) }
    /// A chip whose last memory went is no longer offered: fall back to All.
    private var picked: MemoryView.Filter { chips.contains(filter) ? filter : .all }
    private var shown: [Silo_V1_Memory] { memories.filter { MemoryView.shows(picked, $0) } }
    private var live: Int { memories.filter { MemoryView.shows(.all, $0) }.count }

    var body: some View {
        PageScroll(spacing: 18) {
            Text("What the Bot keeps across conversations: facts, how you want things done, what it learned works, and what it was last working on. It is told your preferences, its lessons and its most recent work every time, and the facts in full while they are few, as a summary once they are many.")
                .font(.silo(13.5))
                .foregroundStyle(Theme.ink2)
                .fixedSize(horizontal: false, vertical: true)
            if !loaded || !memories.isEmpty || searchMode {
                VStack(alignment: .leading, spacing: 4) {
                    SearchBox(prompt: "Search by meaning, e.g. “what does the user drink”", text: $query, searching: searching) {
                        Task { await search() }
                    }
                    if loaded && !searchMode {
                        FilterChips(options: chips.map { (value: $0, label: $0.label) },
                                    selection: Binding(get: { picked }, set: { filter = $0 }))
                    }
                }
            }
            if !loaded {
                SkeletonRows(count: 4, height: 64)
            } else if searchMode {
                if let results {
                    if results.isEmpty {
                        EmptyWell(title: searchFailed ? "Search failed." : "Nothing matches.") {
                            Button("Clear search") { query = "" }.buttonStyle(.ghost(tint: Theme.cobalt)).controlSize(.small)
                        }
                    } else {
                        Panel { rows(results, scored: true) }
                    }
                } else {
                    SkeletonRows(count: 3, height: 64)
                }
            } else if memories.isEmpty {
                EmptyWell(symbol: "brain", title: "No memories yet",
                          message: "\(model.selectedBot?.name ?? "The Bot") saves what matters from your chats.")
            } else if shown.isEmpty {
                EmptyWell(title: "Nothing matches.") {
                    Button("Show all") { filter = .all }.buttonStyle(.ghost(tint: Theme.cobalt)).controlSize(.small)
                }
            } else {
                ForEach(chatGroups(shown, updatedAt: { parseDate($0.createdAt) })) { group in
                    VStack(alignment: .leading, spacing: 8) {
                        HStack(spacing: 8) {
                            SectionLabel(text: group.title)
                            Text("\(group.items.count)").font(.siloMono(11)).foregroundStyle(Theme.ink3)
                        }
                        .padding(.horizontal, 4)
                        Panel { rows(group.items, scored: false) }
                    }
                }
            }
        }
        .pageActions {
            if live > 0 { Chip(text: "\(live)").padding(.trailing, 10) }
        }
        .sensoryFeedback(.success, trigger: kept)
        // Searches as you type, a moment after the last key, as the web does.
        .task(id: query) {
            guard searchMode else {
                results = nil
                searchFailed = false
                return
            }
            try? await Task.sleep(for: .milliseconds(350))
            guard !Task.isCancelled else { return }
            await search()
        }
        .refreshable { await load() }
        .task(id: model.selectedBotID) {
            filter = .all
            query = ""
            await load()
        }
    }

    private func rows(_ list: [Silo_V1_Memory], scored: Bool) -> some View {
        ForEach(list, id: \.id) { memory in
            let waiting = memory.status == "tentative"
            let retired = memory.status == "retired"
            HStack(alignment: .top, spacing: 8) {
                VStack(alignment: .leading, spacing: 5) {
                    if scored {
                        Chip(text: "\(matchPercent(memory.distance))% match", tint: Theme.cobalt, fill: Theme.cobaltPale)
                    }
                    Text(memory.content)
                        .font(.silo(14))
                        .foregroundStyle(retired ? Theme.ink3 : Theme.ink)
                        .strikethrough(retired, color: Theme.ink3)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                    meta(memory)
                    if manager && (waiting || retired) {
                        Button(waiting ? "Keep" : "Put back") { Task { await keep(memory) } }
                            .buttonStyle(.quiet)
                            .controlSize(.small)
                            .padding(.top, 3)
                            .accessibilityHint(waiting ? "The Bot is told it from now on" : "The Bot is told it again")
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if manager {
                    ArmedGlyph(symbol: "trash", label: "Delete memory") { Task { await delete(memory) } }
                }
            }
            .padding(.leading, 14)
            .padding(.trailing, manager ? 6 : 14)
            .padding(.vertical, 10)
        }
    }

    /// Its kind (a fact carries none), when, whether it is only noticed or was retired, how often
    /// it was used, the chat it was collected from, when it was last recalled. It wraps: a phone is
    /// narrower than all of that.
    private func meta(_ memory: Silo_V1_Memory) -> some View {
        var parts: [Text] = []
        let kind = MemoryView.kindWord(memory.kind)
        if !kind.isEmpty { parts.append(Text(kind).foregroundStyle(Theme.ink2)) }
        if !memory.createdAt.isEmpty { parts.append(Text(shortDay(memory.createdAt))) }
        if memory.status == "tentative" { parts.append(Text("noticed, not yet relied on")) }
        if memory.status == "retired" && !memory.retiredAt.isEmpty {
            let day = shortDay(memory.retiredAt)
            parts.append(Text(memory.supersededBy.isEmpty ? "forgotten \(day)" : "replaced \(day)"))
        }
        if memory.useCount > 0 {
            parts.append(Text(memory.useCount == 1 ? "used in 1 chat" : "used in \(memory.useCount) chats"))
        }
        if !memory.lastUsedAt.isEmpty { parts.append(Text("recalled \(shortDay(memory.lastUsedAt))")) }
        let line = parts.enumerated().reduce(Text("")) { acc, item in
            item.offset == 0 ? item.element : Text("\(acc)  ·  \(item.element)")
        }
        return VStack(alignment: .leading, spacing: 2) {
            line
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityHint(memory.status == "tentative"
                    ? "Worked out, not said. The Bot is told it once it shows again in a later conversation, or when you keep it." : "")
            if !memory.chatID.isEmpty {
                Button { openChat(memory.chatID) } label: {
                    HStack(spacing: 3) {
                        Image(systemName: "bubble.left").font(.system(size: 10))
                        Text("collected")
                    }
                    .frame(minHeight: 28)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Open the chat it came from")
            }
        }
        .font(.siloMono(11.5))
        .foregroundStyle(Theme.ink3)
    }

    private func openChat(_ id: String) {
        if let chat = model.chats.first(where: { $0.id == id }) { model.openChat(chat) } else { model.showChat(id) }
    }

    private func load() async {
        guard let botID = model.selectedBotID else { return }
        do {
            let list = try await model.client.listMemories(botID: botID)
            withAnimation(Motion.state) { memories = list }
        } catch { await model.report(error) }
        loaded = true
    }

    private func search() async {
        guard let botID = model.selectedBotID else { return }
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { results = nil; return }
        searching = true
        defer { searching = false }
        do {
            let found = try await model.client.searchMemories(botID: botID, query: q)
            // A later key may have moved on; only the answer to what is typed now stands.
            guard q == query.trimmingCharacters(in: .whitespacesAndNewlines) else { return }
            searchFailed = false
            results = found
        } catch {
            searchFailed = true
            results = []
        }
    }

    /// Keeps a noticed memory or puts a retired one back: the Bot is told it from now on.
    private func keep(_ memory: Silo_V1_Memory) async {
        guard let botID = model.selectedBotID else { return }
        do {
            let now = try await model.client.keepMemory(botID: botID, id: memory.id)
            withAnimation(Motion.state) {
                memories = memories.map { $0.id == memory.id ? now : $0 }
                results = results?.map { item in
                    guard item.id == memory.id else { return item }
                    var next = now
                    next.distance = item.distance
                    return next
                }
            }
            kept += 1
        } catch { await model.report(error) }
    }

    private func delete(_ memory: Silo_V1_Memory) async {
        guard let botID = model.selectedBotID else { return }
        do {
            try await model.client.deleteMemory(botID: botID, id: memory.id)
            withAnimation(Motion.state) {
                memories.removeAll { $0.id == memory.id }
                results?.removeAll { $0.id == memory.id }
            }
        } catch { await model.report(error) }
    }
}
