struct Greeter {
    func greet(_ name: String) -> String {
        "Hello \(name)"
    }
}

func makeGreeting(name: String) -> String {
    Greeter().greet(name)
}
