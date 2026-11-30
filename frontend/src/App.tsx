import { ConfirmationProvider } from "./components/ui/ConfirmDialog";
import { TooltipProvider } from "./components/ui/Tooltip";
import { NavigationStackProvider } from "./context/NavigationStackProvider";
import WorkspacePage from "./pages/WorkspacePage";

export default function App() {
  return (
    <TooltipProvider>
      <ConfirmationProvider>
        <NavigationStackProvider>
          <WorkspacePage />
        </NavigationStackProvider>
      </ConfirmationProvider>
    </TooltipProvider>
  );
}
