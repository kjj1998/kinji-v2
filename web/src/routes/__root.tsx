import {
	ColorSchemeScript,
	MantineProvider,
	mantineHtmlProps,
} from "@mantine/core";
import { createRootRoute, HeadContent, Scripts } from "@tanstack/react-router";
import appCss from "../styles.css?url";
import { cssVariablesResolver, theme } from "../theme";

export const Route = createRootRoute({
	head: () => ({
		meta: [
			{ charSet: "utf-8" },
			{ name: "viewport", content: "width=device-width, initial-scale=1" },
			{ title: "kinji" },
		],
		links: [{ rel: "stylesheet", href: appCss }],
	}),
	shellComponent: RootDocument,
});

function RootDocument({ children }: { children: React.ReactNode }) {
	return (
		<html lang="en" {...mantineHtmlProps}>
			<head>
				<HeadContent />
				<ColorSchemeScript forceColorScheme="light" />
			</head>
			<body>
				<MantineProvider
					theme={theme}
					cssVariablesResolver={cssVariablesResolver}
					forceColorScheme="light"
				>
					{children}
				</MantineProvider>
				<Scripts />
			</body>
		</html>
	);
}
