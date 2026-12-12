import Testing
import Foundation
@testable import EasyAgentBackend

@Test func verifyDirectPair() throws {
    let raw = "EA1|192.168.1.10|41000|43000|AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=|AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
    let box = Data(base64Encoded: "AAECAwQFBgcICQoLJmO3eqSEo3rsIPbq0IgZDOK35lWRGj4dWQaE5HwIYdNgcc+dzqBz+RXFHozp5klZjzgB7Du3wrte9kt4eYKUj+jEKNAQnlIu10nDnGtPgdk=")!
    let (host, token) = try DirectPair(raw).open(box)
    #expect(host.baseURL.absoluteString == "http://192.168.1.10:41000")
    #expect(token == String(repeating: "a", count: 64))
    #expect((try? DirectPair(raw.replacingOccurrences(of: "41000", with: "41001")).open(box)) == nil)
    #expect((try? DirectPair(raw.replacingOccurrences(of: "192.168.1.10", with: "127.0.0.1"))) == nil)
}
