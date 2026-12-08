import Foundation

// What an artifact on the Artifacts page offers beyond opening it. Port of the card's buttons in
// `web/src/Artifact.tsx` (`ArtifactCard`, `AppCard`).

/// A card from before versions has no id the server knows: it can be neither shared nor saved.
public func artifactIsLegacy(_ artifactID: String) -> Bool { artifactID.hasPrefix("path:") }

/// A public link: files and apps, never a skill (a skill is saved instead).
public func artifactCanShare(_ item: Silo_V1_ArtifactItem) -> Bool {
    item.type != "skill" && !artifactIsLegacy(item.id)
}

/// Where a skill's version stands: not a skill, still to save, or saved to the Workspace's skills.
public enum SkillSave: Equatable, Sendable {
    case none
    case unsaved
    case saved
}

/// A skill is saved one version at a time: the version shown is saved when `saved` names it.
public func artifactSkillSave(_ item: Silo_V1_ArtifactItem, version n: Int32) -> SkillSave {
    guard item.type == "skill", !artifactIsLegacy(item.id) else { return .none }
    return item.saved > 0 && item.saved == n ? .saved : .unsaved
}

/// What the share sheet says about a version that has no link yet.
public func artifactShareNote(version n: Int32) -> String {
    "Anyone with the link can open version \(n), even while the Bot is stopped."
}

/// Why no link can be made: the operator has no content host.
public let artifactShareUnavailable = "Public links need a content host: the operator sets content.host."
