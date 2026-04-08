import Foundation
import Support

public struct AppCoordinator {
    let greeter: Greeter
    let token: SupportToken

    public init(greeter: Greeter = Greeter()) {
        self.greeter = greeter
        self.token = SupportToken()
    }

    public func start() -> String {
        makeGreeting(name: "world")
    }
}
