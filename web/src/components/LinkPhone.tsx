import { useQuery } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";

import { Dialog } from "@/components/Dialog";
import { FormError } from "@/components/Field";
import { Button } from "@/components/ui/button";
import { fetchPairing, type NoticeSource, type Room } from "@/lib/api";

/** The codes of a service last some seconds, and asking is what keeps them coming. */
const EVERY = 2000;

/** Shows the code that links a phone to a connector, for as long as it is open. */
export function LinkPhone({ room, source, onClose }: { room: Room; source: NoticeSource; onClose: () => void }) {
  const pairing = useQuery({
    queryKey: ["pairing", room.id, source.id],
    queryFn: () => fetchPairing(room.id, source.id),
    refetchInterval: (q) => (q.state.data?.state === "done" ? false : EVERY),
    gcTime: 0,
  });
  const now = pairing.data;
  const linked = now?.state === "done";
  return (
    <Dialog
      title={`Link a phone to ${source.name}`}
      onClose={onClose}
      actions={
        <Button variant={linked ? "default" : "outline"} onClick={onClose}>
          {linked ? "Done" : "Cancel"}
        </Button>
      }
    >
      <div role="status" className="space-y-4 text-center">
        {linked ? (
          <p className="py-6 font-medium">Linked{now.account && ` · ${now.account}`}</p>
        ) : now?.code ? (
          <>
            <QRCodeSVG value={now.code} title="Code to scan with the phone" size={264} marginSize={4} className="mx-auto max-w-full rounded-md" />
            {now.how && <p>{now.how}</p>}
            <p className="text-[13px] text-muted-foreground">The code changes by itself. Whoever scans it links their phone, so do not share it.</p>
          </>
        ) : (
          <p className="py-6 text-muted-foreground">
            {now?.connected === false ? "The connector is not running. Start it, and the code appears here." : "Asking for a code…"}
          </p>
        )}
        {!linked && now?.problem && <p className="text-[13px] text-attention">{now.problem}</p>}
      </div>
      <FormError error={pairing.error} />
    </Dialog>
  );
}
